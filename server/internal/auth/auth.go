// Package auth implements NullRoute DNS account keys and session tokens.
//
// Account keys are four words from a 2,048-word list (44 bits of entropy) or,
// for compatibility with older clients, 16 decimal digits. The server stores
// only a keyed hash (HMAC-SHA256 with a server-held pepper), never the key.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed wordlist.txt
var wordlistRaw string

var (
	wordlist []string
	wordSet  map[string]struct{}
)

func init() {
	for _, w := range strings.Fields(wordlistRaw) {
		w = strings.ToLower(w)
		if w == "" {
			continue
		}
		wordlist = append(wordlist, w)
	}
	if len(wordlist) != 2048 {
		panic(fmt.Sprintf("auth: wordlist must contain 2048 words, got %d", len(wordlist)))
	}
	wordSet = make(map[string]struct{}, len(wordlist))
	for _, w := range wordlist {
		wordSet[w] = struct{}{}
	}
}

// GenerateKey returns a new four-word account key joined by hyphens.
func GenerateKey() (string, error) {
	words := make([]string, 4)
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := 0; i < 4; i++ {
		// 2048 divides 65536 evenly, so the modulo is unbiased.
		idx := int(binary.BigEndian.Uint16(buf[i*2:i*2+2]) % 2048)
		words[i] = wordlist[idx]
	}
	return strings.Join(words, "-"), nil
}

// NormalizeKey canonicalizes user input into either "w1-w2-w3-w4" or 16
// digits. It accepts upper case, spaces, unicode dashes, and the spaced
// numeric format shown by the dashboard.
func NormalizeKey(input string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(input))
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015', '\u2212', '\uFE58', '\uFE63', '\uFF0D':
			return '-'
		}
		return r
	}, s)

	onlyDigits := true
	for _, r := range s {
		if !(r >= '0' && r <= '9') && r != ' ' && r != '-' && r != '\t' && r != '\n' && r != '\r' {
			onlyDigits = false
			break
		}
	}
	if onlyDigits {
		var b strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		if b.Len() == 16 {
			return b.String(), nil
		}
		return "", errors.New("invalid account key format")
	}

	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || unicode.IsSpace(r) {
			return r
		}
		return -1
	}, s)
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || unicode.IsSpace(r) })
	if len(parts) != 4 {
		return "", errors.New("invalid account key format")
	}
	for _, p := range parts {
		if _, ok := wordSet[p]; !ok {
			return "", errors.New("invalid account key format")
		}
	}
	return strings.Join(parts, "-"), nil
}

// FormatKey returns the display form of a normalized key.
func FormatKey(normalized string) string {
	if len(normalized) == 16 {
		var b strings.Builder
		for i := 0; i < 16; i += 4 {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(normalized[i : i+4])
		}
		return b.String()
	}
	parts := strings.Split(normalized, "-")
	if len(parts) == 4 {
		return strings.Join(parts, " - ")
	}
	return normalized
}

// HashKey returns the lookup hash stored in the database for a key.
func HashKey(pepper []byte, normalized string) string {
	mac := hmac.New(sha256.New, pepper)
	mac.Write([]byte("nullroute-key-v1:"))
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}

// NewSessionToken creates an opaque session token and the hash stored server-side.
func NewSessionToken() (token, hash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(buf)
	return token, HashSessionToken(token), nil
}

// HashSessionToken hashes an opaque session token for database lookup.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewAccountID returns an account identifier such as "a3f9c2a1b4d5e6f7".
func NewAccountID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return "a" + hex.EncodeToString(buf)
}

// NewProfileID returns a profile (device) identifier such as "p9f3a2c1b4d".
func NewProfileID() string {
	buf := make([]byte, 5)
	if _, err := rand.Read(buf); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return "p" + hex.EncodeToString(buf)
}

// ValidProfileID reports whether id is safe for use in URLs and paths.
func ValidProfileID(id string) bool {
	if id == "" || len(id) > 64 || id[0] == '-' {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// RateLimiter is a small in-memory fixed-window limiter used for auth and
// account creation throttling. It is intentionally per-process; deploy one
// replica or front it with a shared limiter for multi-node setups.
type RateLimiter struct {
	mu      sync.Mutex
	windows map[string]*limitWindow
}

type limitWindow struct {
	count int
	reset time.Time
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{windows: make(map[string]*limitWindow)}
}

// Allow records one attempt for key. It returns false and the time until the
// window resets when limit is exceeded.
func (l *RateLimiter) Allow(key string, limit int, window time.Duration) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.windows) > 4096 {
		for k, w := range l.windows {
			if now.After(w.reset) {
				delete(l.windows, k)
			}
		}
	}
	w, ok := l.windows[key]
	if !ok || now.After(w.reset) {
		l.windows[key] = &limitWindow{count: 1, reset: now.Add(window)}
		return true, 0
	}
	if w.count >= limit {
		return false, time.Until(w.reset)
	}
	w.count++
	return true, 0
}

// Reset clears the counter for key (for example after a successful login).
func (l *RateLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.windows, key)
	l.mu.Unlock()
}

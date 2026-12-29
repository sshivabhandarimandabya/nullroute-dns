package auth

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateKey(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		key, err := GenerateKey()
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		parts := strings.Split(key, "-")
		if len(parts) != 4 {
			t.Fatalf("key %q does not have 4 words", key)
		}
		for _, p := range parts {
			if _, ok := wordSet[p]; !ok {
				t.Fatalf("word %q is not in the BIP-39 list", p)
			}
		}
		norm, err := NormalizeKey(key)
		if err != nil || norm != key {
			t.Fatalf("NormalizeKey(%q) = %q, %v", key, norm, err)
		}
		seen[key] = true
	}
	if len(seen) < 45 {
		t.Fatalf("expected distinct keys, got %d", len(seen))
	}
}

func TestNormalizeKey(t *testing.T) {
	valid := map[string]string{
		"abandon-ability-able-about":                     "abandon-ability-able-about",
		"  Abandon - Ability - Able - About  ":           "abandon-ability-able-about",
		"ABANDON\tability\nable about":                   "abandon-ability-able-about",
		"abandon\u2014ability\u2013able\u2014about":      "abandon-ability-able-about",
		"abandon\uFF0Dability\u2010able\u2212about":      "abandon-ability-able-about",
		"1234 5678 9012 3456":                            "1234567890123456",
		"1234567890123456":                               "1234567890123456",
		"1234-5678-9012-3456":                            "1234567890123456",
		" 1234   5678\t9012\n3456 ":                      "1234567890123456",
	}
	for in, want := range valid {
		got, err := NormalizeKey(in)
		if err != nil || got != want {
			t.Errorf("NormalizeKey(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	invalid := []string{
		"", "abandon ability able", "abandon-ability-able-about-extra",
		"abcd-efgh-ijkl-mnop", "1234 5678", "1234 5678 9012", "12345678901234567",
		"1234 5678 9012 abcd", "abandon_ability_able_about", "abandon-ability-able-about-extra-word",
	}
	for _, in := range invalid {
		if got, err := NormalizeKey(in); err == nil {
			t.Errorf("NormalizeKey(%q) = %q, want error", in, got)
		}
	}
}

func TestFormatKey(t *testing.T) {
	if got := FormatKey("1234567890123456"); got != "1234 5678 9012 3456" {
		t.Errorf("numeric format = %q", got)
	}
	if got := FormatKey("abandon-ability-able-about"); got != "abandon - ability - able - about" {
		t.Errorf("word format = %q", got)
	}
}

func TestHashKey(t *testing.T) {
	pepper := []byte("0123456789abcdef0123456789abcdef")
	h1 := HashKey(pepper, "abandon-ability-able-about")
	h2 := HashKey(pepper, "abandon-ability-able-about")
	if h1 != h2 {
		t.Fatal("HashKey is not deterministic")
	}
	if len(h1) != 64 {
		t.Fatalf("HashKey length = %d", len(h1))
	}
	if h3 := HashKey([]byte("another-pepper-another-pepper!!"), "abandon-ability-able-about"); h3 == h1 {
		t.Fatal("HashKey must depend on the pepper")
	}
	if HashKey(pepper, "about-able-ability-abandon") == h1 {
		t.Fatal("different keys must not collide")
	}
}

func TestSessionTokens(t *testing.T) {
	tok, hash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	if tok == "" || hash == "" || strings.ContainsAny(tok, "+/=") {
		t.Fatalf("unexpected token %q / hash %q", tok, hash)
	}
	if HashSessionToken(tok) != hash {
		t.Fatal("session token hash mismatch")
	}
	tok2, _, _ := NewSessionToken()
	if tok2 == tok {
		t.Fatal("session tokens must be random")
	}
}

func TestIDsAndProfileValidation(t *testing.T) {
	a := NewAccountID()
	if len(a) != 17 || a[0] != 'a' {
		t.Fatalf("account id = %q", a)
	}
	p := NewProfileID()
	if len(p) != 11 || p[0] != 'p' {
		t.Fatalf("profile id = %q", p)
	}
	for _, id := range []string{"p123", "abc-DEF_9", "A"} {
		if !ValidProfileID(id) {
			t.Errorf("ValidProfileID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "-abc", "a b", "a/b", strings.Repeat("a", 65), "a.b", "ü"} {
		if ValidProfileID(id) {
			t.Errorf("ValidProfileID(%q) = true", id)
		}
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter()
	for i := 0; i < 2; i++ {
		if ok, _ := rl.Allow("k", 2, time.Minute); !ok {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
	}
	ok, retry := rl.Allow("k", 2, time.Minute)
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("third attempt: ok=%v retry=%v", ok, retry)
	}
	if ok, _ := rl.Allow("other", 2, time.Minute); !ok {
		t.Fatal("other keys must be independent")
	}
	rl.Reset("k")
	if ok, _ := rl.Allow("k", 2, time.Minute); !ok {
		t.Fatal("Reset should clear the window")
	}
}

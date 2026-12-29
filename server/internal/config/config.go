package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nullroutedns/server/internal/providers"
)

// Config is the runtime configuration for the NullRoute DNS server. Every
// field can be set through an environment variable; see Load.
type Config struct {
	Brand               string
	ListenAddr          string
	DBPath              string
	ListsDir            string
	WebDir              string
	PublicURL           string
	DoHBaseURL          string
	DoTHostnameSuffix   string
	DoHHosts            []string
	ReleaseRepo         string
	LatestClientVersion string
	DotListen           string
	DotCertFile         string
	DotKeyFile          string
	Upstreams           []string
	ProviderUpstreams   map[string][]string // provider id -> targets; providers absent here fall back to Upstreams
	KeyPepper           []byte
	QueryRetentionHours int
	SessionTTLDays      int
	DeviceLimit         int
	CustomRulesLimit    int
	TrustProxy          bool
	SecureCookies       bool
	ReloadInterval      time.Duration
}

// Load reads configuration from the environment and prepares data
// directories. It never requires a config file.
func Load() (Config, error) {
	c := Config{
		Brand:               env("BRAND_NAME", "NullRoute DNS"),
		ListenAddr:          env("LISTEN_ADDR", ":8080"),
		DBPath:              env("DATABASE_PATH", "./data/nullroutedns.db"),
		ListsDir:            env("LISTS_DIR", "./lists/dist"),
		WebDir:              env("WEB_DIR", "./web/dist"),
		PublicURL:           strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/"),
		DoHBaseURL:          strings.TrimRight(env("DOH_BASE_URL", ""), "/"),
		DoTHostnameSuffix:   strings.Trim(strings.ToLower(env("DOT_HOSTNAME_SUFFIX", "dns.nullroute.example")), "."),
		ReleaseRepo:         env("RELEASE_REPO", "your-org/nullroutedns"),
		LatestClientVersion: strings.TrimSpace(env("CLIENT_LATEST_VERSION", "")),
		DotListen:           env("DOT_LISTEN", ""),
		DotCertFile:         env("DOT_CERT_FILE", ""),
		DotKeyFile:          env("DOT_KEY_FILE", ""),
		QueryRetentionHours: envInt("QUERY_RETENTION_HOURS", 24),
		SessionTTLDays:      envInt("SESSION_TTL_DAYS", 30),
		DeviceLimit:         envInt("DEVICE_LIMIT", 3),
		CustomRulesLimit:    envInt("CUSTOM_RULES_LIMIT", 1000),
		TrustProxy:          env("TRUST_PROXY", "0") == "1",
		ReloadInterval:      envDuration("LISTS_RELOAD_INTERVAL", 2*time.Minute),
	}

	if c.DoHBaseURL == "" {
		c.DoHBaseURL = c.PublicURL + "/dns-query"
	}
	if c.QueryRetentionHours < 1 {
		c.QueryRetentionHours = 24
	}
	if c.QueryRetentionHours > 24*90 {
		c.QueryRetentionHours = 24 * 90
	}
	if c.SessionTTLDays < 1 {
		c.SessionTTLDays = 30
	}
	if c.DeviceLimit < 1 {
		c.DeviceLimit = 3
	}
	if c.CustomRulesLimit < 1 {
		c.CustomRulesLimit = 1000
	}
	for _, h := range strings.Split(env("DOH_HOSTS", ""), ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			c.DoHHosts = append(c.DoHHosts, h)
		}
	}
	c.Upstreams = splitTargets(env("UPSTREAM_DNS", "udp://9.9.9.9:53,udp://1.1.1.1:53"))
	if len(c.Upstreams) == 0 {
		return c, fmt.Errorf("UPSTREAM_DNS must contain at least one resolver")
	}
	c.ProviderUpstreams = make(map[string][]string, len(providers.PoolIDs))
	for _, id := range providers.PoolIDs {
		envName := providers.EnvVar(id)
		raw := strings.TrimSpace(os.Getenv(envName))
		switch {
		case raw == "", strings.EqualFold(raw, "none"):
			// Unset or disabled: devices that select this provider fall back to UPSTREAM_DNS.
		default:
			targets := splitTargets(raw)
			if len(targets) == 0 {
				return c, fmt.Errorf("%s must contain at least one resolver or be \"none\"", envName)
			}
			c.ProviderUpstreams[id] = targets
		}
	}
	if err := validateHTTPURL("PUBLIC_URL", c.PublicURL); err != nil {
		return c, err
	}
	if err := validateHTTPURL("DOH_BASE_URL", c.DoHBaseURL); err != nil {
		return c, err
	}
	c.SecureCookies = strings.HasPrefix(strings.ToLower(c.PublicURL), "https://")

	if strings.TrimSpace(c.ListsDir) == "" {
		return c, fmt.Errorf("LISTS_DIR must not be empty")
	}
	if err := os.MkdirAll(filepath.Dir(c.DBPath), 0o700); err != nil {
		return c, fmt.Errorf("create data directory: %w", err)
	}
	pepper, err := loadKeyPepper(filepath.Dir(c.DBPath))
	if err != nil {
		return c, err
	}
	c.KeyPepper = pepper
	return c, nil
}

// splitTargets splits a comma-separated upstream list, dropping empty items.
func splitTargets(raw string) []string {
	var out []string
	for _, u := range strings.Split(raw, ",") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	return out
}

// IsDoHHost reports whether host (with or without port) serves DoH at /<profile>.
func (c Config) IsDoHHost(host string) bool {
	host = strings.ToLower(host)
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	for _, h := range c.DoHHosts {
		if h == host {
			return true
		}
	}
	return false
}

func validateHTTPURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%s must be an absolute http(s) URL, got %q", name, raw)
	}
	return nil
}

// loadKeyPepper returns ACCOUNT_KEY_PEPPER when set, otherwise a random
// secret persisted beside the database. Losing this secret invalidates all
// account keys, so it lives on disk with the database and owner-only access.
func loadKeyPepper(dir string) ([]byte, error) {
	if raw := strings.TrimSpace(os.Getenv("ACCOUNT_KEY_PEPPER")); raw != "" {
		b, err := hex.DecodeString(raw)
		if err != nil || len(b) < 16 {
			return nil, fmt.Errorf("ACCOUNT_KEY_PEPPER must be at least 32 hex characters")
		}
		return b, nil
	}
	path := filepath.Join(dir, "key.pepper")
	if b, err := os.ReadFile(path); err == nil {
		if dec, derr := hex.DecodeString(strings.TrimSpace(string(b))); derr == nil && len(dec) >= 16 {
			return dec, nil
		}
		return nil, fmt.Errorf("key pepper file %s is invalid", path)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate key pepper: %w", err)
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(secret)+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write key pepper: %w", err)
	}
	return secret, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw := env(key, "")
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := env(key, "")
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}

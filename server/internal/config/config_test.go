package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"nullroutedns/server/internal/policy"
	"nullroutedns/server/internal/providers"
)

// setBaseEnv isolates Load from the host environment.
func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_PATH", filepath.Join(t.TempDir(), "test.db"))
	t.Setenv("PUBLIC_URL", "https://dns.example.test")
	t.Setenv("UPSTREAM_DNS", "udp://9.9.9.9:53,udp://1.1.1.1:53")
	t.Setenv("ACCOUNT_KEY_PEPPER", "")
	for _, id := range providers.PoolIDs {
		t.Setenv(providers.EnvVar(id), "")
	}
}

func TestLoadProviderPoolsUnsetByDefault(t *testing.T) {
	setBaseEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.ProviderUpstreams) != 0 {
		t.Fatalf("ProviderUpstreams = %v, want none when no provider env var is set", cfg.ProviderUpstreams)
	}
	// Every provider pool env var belongs to a provider the policy accepts.
	for _, id := range providers.PoolIDs {
		if id == policy.ProviderAutomatic || !policy.ValidDNSProvider(id) {
			t.Errorf("provider pool id %q is not a policy provider", id)
		}
		if !strings.HasPrefix(providers.EnvVar(id), "UPSTREAM_DNS_") {
			t.Errorf("provider pool %q has unexpected env name %q", id, providers.EnvVar(id))
		}
	}
}

func TestLoadProviderPoolsOverridesAndDisable(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("UPSTREAM_DNS_PRIVACY", " tls://dns.quad9.net:853 , https://dns.quad9.net/dns-query ")
	t.Setenv("UPSTREAM_DNS_SECURITY", "NONE")
	t.Setenv("UPSTREAM_DNS_FILTERING", "udp://192.0.2.53:53")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Providers without a value (and "none") have no pool and fall back to
	// UPSTREAM_DNS.
	want := map[string][]string{
		"privacy":   {"tls://dns.quad9.net:853", "https://dns.quad9.net/dns-query"},
		"filtering": {"udp://192.0.2.53:53"},
	}
	if !reflect.DeepEqual(cfg.ProviderUpstreams, want) {
		t.Errorf("ProviderUpstreams = %v, want %v", cfg.ProviderUpstreams, want)
	}
}

func TestLoadProviderPoolsRejectsEmptyList(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("UPSTREAM_DNS_PERFORMANCE", " , ")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "UPSTREAM_DNS_PERFORMANCE") {
		t.Fatalf("Load error = %v, want UPSTREAM_DNS_PERFORMANCE validation error", err)
	}
	setBaseEnv(t)
	t.Setenv("UPSTREAM_DNS", " , ")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "UPSTREAM_DNS must contain at least one resolver") {
		t.Fatalf("Load error = %v, want UPSTREAM_DNS validation error", err)
	}
}

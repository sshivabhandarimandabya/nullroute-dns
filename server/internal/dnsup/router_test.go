package dnsup

import (
	"context"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// startAnsweringUpstream starts a UDP resolver that answers every A query with
// ip and returns its address.
func startAnsweringUpstream(t *testing.T, ip string) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake upstream: %v", err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		answerA(t, w, req, ip)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

// closedUDPAddr reserves a local UDP port and closes it again so queries to it
// fail immediately.
func closedUDPAddr(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	_ = pc.Close()
	return addr
}

func firstAnswerA(t *testing.T, resp *dns.Msg) string {
	t.Helper()
	if resp == nil {
		t.Fatal("nil DNS response")
	}
	for _, rr := range resp.Answer {
		if a, ok := rr.(*dns.A); ok {
			return a.A.String()
		}
	}
	t.Fatalf("no A answer in %v", resp.Answer)
	return ""
}

func TestRouterSelectsProviderPoolAndFallsBack(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	privacy := startAnsweringUpstream(t, "198.51.100.2")
	security := startAnsweringUpstream(t, "198.51.100.3")
	performance := startAnsweringUpstream(t, "198.51.100.4")
	filtering := startAnsweringUpstream(t, "198.51.100.5")
	dead := closedUDPAddr(t)

	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy":     {"udp://" + privacy},
		"security":    {"udp://" + security},
		"performance": {"udp://" + performance},
		"filtering":   {"udp://" + filtering},
		"broken":      {"udp://" + dead},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	cases := []struct {
		provider  string
		wantIP    string
		wantState string
	}{
		{"privacy", "198.51.100.2", PoolDedicated},
		// Provider ids are stored lowercase but compared case-insensitively.
		{"Security", "198.51.100.3", PoolDedicated},
		{"performance", "198.51.100.4", PoolDedicated},
		{"filtering", "198.51.100.5", PoolDedicated},
		// automatic, unset, and unknown providers use the default pool.
		{"automatic", "198.51.100.1", PoolDefault},
		{"", "198.51.100.1", PoolDefault},
		{" unknown-provider ", "198.51.100.1", PoolDefault},
		// A provider whose pool is dead falls back to the default pool.
		{"broken", "198.51.100.1", PoolFallback},
	}
	for _, tc := range cases {
		resp, err := router.Exchange(context.Background(), tc.provider, aQuery("example.org"))
		if err != nil {
			t.Fatalf("Exchange(%q): %v", tc.provider, err)
		}
		if got := firstAnswerA(t, resp); got != tc.wantIP {
			t.Errorf("Exchange(%q) answer = %s, want %s", tc.provider, got, tc.wantIP)
		}
		if got := router.PoolState(tc.provider); got != tc.wantState {
			t.Errorf("PoolState(%q) = %q, want %q", tc.provider, got, tc.wantState)
		}
	}

	// While the pool cools down, queries go straight to the default pool.
	resp, err := router.Exchange(context.Background(), "broken", aQuery("second.example"))
	if err != nil || firstAnswerA(t, resp) != "198.51.100.1" {
		t.Fatalf("fallback during cooldown: answer=%v err=%v", resp, err)
	}
	// Providers that answered stay dedicated.
	for _, id := range []string{"privacy", "security", "performance", "filtering"} {
		if got := router.PoolState(id); got != PoolDedicated {
			t.Errorf("PoolState(%q) = %q after success, want %q", id, got, PoolDedicated)
		}
	}
}

func TestRouterProviderPoolFailsOverWithinPool(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	live := startAnsweringUpstream(t, "198.51.100.9")
	dead := closedUDPAddr(t)

	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"security": {"udp://" + dead, "udp://" + live},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	resp, err := router.Exchange(context.Background(), "security", aQuery("failover.example"))
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if got := firstAnswerA(t, resp); got != "198.51.100.9" {
		t.Fatalf("answer = %s, want the provider pool's live upstream", got)
	}
	if got := router.PoolState("security"); got != PoolDedicated {
		t.Fatalf("PoolState = %q, want %q", got, PoolDedicated)
	}
}

func TestRouterCooldownRetryAndDoubleFailure(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	dead := closedUDPAddr(t)
	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy": {"udp://" + dead},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	router.cooldown = 40 * time.Millisecond

	resp, err := router.Exchange(context.Background(), "privacy", aQuery("a.example"))
	if err != nil || firstAnswerA(t, resp) != "198.51.100.1" {
		t.Fatalf("first failure did not fall back: answer=%v err=%v", resp, err)
	}
	if got := router.PoolState("privacy"); got != PoolFallback {
		t.Fatalf("PoolState after failure = %q, want %q", got, PoolFallback)
	}
	// Once the cooldown passes the pool is eligible again; a new failure opens
	// the circuit for another window.
	time.Sleep(60 * time.Millisecond)
	if got := router.PoolState("privacy"); got != PoolDedicated {
		t.Fatalf("PoolState after cooldown = %q, want %q", got, PoolDedicated)
	}
	resp, err = router.Exchange(context.Background(), "privacy", aQuery("b.example"))
	if err != nil || firstAnswerA(t, resp) != "198.51.100.1" {
		t.Fatalf("second failure did not fall back: answer=%v err=%v", resp, err)
	}
	if got := router.PoolState("privacy"); got != PoolFallback {
		t.Fatalf("PoolState after second failure = %q, want %q", got, PoolFallback)
	}

	// When both the provider pool and the default pool fail, Exchange errors.
	deadDefault := closedUDPAddr(t)
	bad, err := NewRouter([]string{"udp://" + deadDefault}, map[string][]string{
		"privacy": {"udp://" + dead},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := bad.Exchange(ctx, "privacy", aQuery("both-dead.example")); err == nil {
		t.Fatal("expected an error when the provider pool and the default pool both fail")
	}
}

func TestRouterCanceledQueryDoesNotTripPool(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	// A UDP socket that receives queries but never replies; the client cancels.
	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy": {"udp://" + silent.LocalAddr().String()},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(60 * time.Millisecond)
		cancel()
	}()
	if _, err := router.Exchange(ctx, "privacy", aQuery("slow.example")); err == nil {
		t.Fatal("expected an error for a canceled query")
	}
	if got := router.PoolState("privacy"); got != PoolDedicated {
		t.Fatalf("canceled query marked the pool unavailable: state=%q", got)
	}
}

func TestRouterActiveResolvers(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	privacy := startAnsweringUpstream(t, "198.51.100.2")
	dead := closedUDPAddr(t)
	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy":  {"udp://" + privacy},
		"security": {"udp://" + dead},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	// Fake upstreams listen on distinct ports and Hosts keeps non-default
	// ports, so each label identifies one pool.
	cases := []struct {
		provider string
		want     string
	}{
		{"automatic", def},
		{"privacy", privacy},
		{"filtering", def}, // no pool configured: queries use the default pool
		{"security", dead}, // dedicated until its first failure
	}
	for _, tc := range cases {
		if got := router.ActiveResolvers(tc.provider); !reflect.DeepEqual(got, []string{tc.want}) {
			t.Errorf("ActiveResolvers(%q) = %v, want [%s]", tc.provider, got, tc.want)
		}
	}
	// While the security pool cools down, its queries use the default pool.
	if _, err := router.Exchange(context.Background(), "security", aQuery("dead.example")); err != nil {
		t.Fatalf("Exchange(security): %v", err)
	}
	if got := router.ActiveResolvers("security"); !reflect.DeepEqual(got, []string{def}) {
		t.Errorf("ActiveResolvers(security) during cooldown = %v, want [%s]", got, def)
	}
}

func TestPoolHosts(t *testing.T) {
	p, err := NewPool([]string{
		"udp://1.1.1.1:53",
		"1.1.1.1", // duplicate of the first target
		"tls://dns.quad9.net:853",
		"https://dns.quad9.net/dns-query",
		"udp://[2001:db8::1]:5353",
		"tls://resolver.example:8853",
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	want := []string{"1.1.1.1", "dns.quad9.net", "[2001:db8::1]:5353", "resolver.example:8853"}
	if got := p.Hosts(); !reflect.DeepEqual(got, want) {
		t.Errorf("Hosts() = %v, want %v", got, want)
	}
}

func TestRouterProviderPoolRecoversAfterCooldown(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	dead := closedUDPAddr(t)
	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy": {"udp://" + dead},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	router.cooldown = 40 * time.Millisecond

	resp, err := router.Exchange(context.Background(), "privacy", aQuery("down.example"))
	if err != nil || firstAnswerA(t, resp) != "198.51.100.1" {
		t.Fatalf("first failure did not fall back: answer=%v err=%v", resp, err)
	}
	if got := router.PoolState("privacy"); got != PoolFallback {
		t.Fatalf("PoolState after failure = %q, want %q", got, PoolFallback)
	}

	// Bring the provider upstream up on the same address after the cooldown.
	time.Sleep(60 * time.Millisecond)
	pc, err := net.ListenPacket("udp", dead)
	if err != nil {
		t.Fatalf("listen on %s: %v", dead, err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		answerA(t, w, req, "198.51.100.7")
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	probe := &dns.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, err := probe.Exchange(aQuery("ready.example"), dead); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("provider upstream did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}

	resp, err = router.Exchange(context.Background(), "privacy", aQuery("up.example"))
	if err != nil {
		t.Fatalf("Exchange after recovery: %v", err)
	}
	if got := firstAnswerA(t, resp); got != "198.51.100.7" {
		t.Fatalf("answer after recovery = %s, want the provider pool answer", got)
	}
	if got := router.PoolState("privacy"); got != PoolDedicated {
		t.Fatalf("PoolState after recovery = %q, want %q", got, PoolDedicated)
	}
}

func TestRouterAccessorsAndValidation(t *testing.T) {
	def := startAnsweringUpstream(t, "198.51.100.1")
	privacy := startAnsweringUpstream(t, "198.51.100.2")
	security := startAnsweringUpstream(t, "198.51.100.3")

	router, err := NewRouter([]string{"udp://" + def}, map[string][]string{
		"privacy":  {"udp://" + privacy},
		"Security": {"udp://" + security},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	if got := router.Providers(); !reflect.DeepEqual(got, []string{"privacy", "security"}) {
		t.Errorf("Providers() = %v", got)
	}
	if got := router.DefaultUpstreams(); !reflect.DeepEqual(got, []string{"udp://" + def}) {
		t.Errorf("DefaultUpstreams() = %v", got)
	}
	if got := router.ProviderUpstreams("PRIVACY"); !reflect.DeepEqual(got, []string{"udp://" + privacy}) {
		t.Errorf("ProviderUpstreams(PRIVACY) = %v", got)
	}
	if got := router.ProviderUpstreams("automatic"); got != nil {
		t.Errorf("ProviderUpstreams(automatic) = %v, want nil", got)
	}
	if got := router.PoolState("automatic"); got != PoolDefault {
		t.Errorf("PoolState(automatic) = %q", got)
	}

	// No provider pools at all: every provider resolves through the default.
	plain, err := NewRouter([]string{"udp://" + def}, nil)
	if err != nil {
		t.Fatalf("NewRouter(nil providers): %v", err)
	}
	if len(plain.Providers()) != 0 || plain.PoolState("privacy") != PoolDefault {
		t.Errorf("plain router providers=%v state=%q", plain.Providers(), plain.PoolState("privacy"))
	}
	if resp, err := plain.Exchange(context.Background(), "filtering", aQuery("x.example")); err != nil || firstAnswerA(t, resp) != "198.51.100.1" {
		t.Errorf("plain router fallback failed: resp=%v err=%v", resp, err)
	}

	// Validation: invalid default, invalid provider target, empty pool,
	// reserved/empty provider ids.
	badCases := []struct {
		name      string
		def       []string
		providers map[string][]string
		wantSub   string
	}{
		{"no default", nil, nil, "no upstream resolvers"},
		{"bad default scheme", []string{"ftp://example.test"}, nil, "unsupported upstream scheme"},
		{"bad provider target", []string{"udp://" + def}, map[string][]string{"privacy": {"ftp://bad"}}, "provider \"privacy\""},
		{"empty provider pool", []string{"udp://" + def}, map[string][]string{"privacy": nil}, "provider \"privacy\""},
		{"reserved provider id", []string{"udp://" + def}, map[string][]string{"Automatic": {"udp://" + def}}, "reserved"},
		{"blank provider id", []string{"udp://" + def}, map[string][]string{" ": {"udp://" + def}}, "empty provider id"},
	}
	for _, tc := range badCases {
		_, err := NewRouter(tc.def, tc.providers)
		if err == nil {
			t.Errorf("%s: expected an error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: error = %q, want substring %q", tc.name, err, tc.wantSub)
		}
	}
}

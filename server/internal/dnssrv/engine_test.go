package dnssrv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"nullroutedns/server/internal/dnsup"
	"nullroutedns/server/internal/hub"
	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/policy"
	"nullroutedns/server/internal/store"
)

type testEnv struct {
	engine   *Engine
	store    *store.Store
	logger   *Logger
	hub      *hub.Hub
	sawECS   *atomic.Bool
	listsDir string
}

func writeListCatalog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	type entry struct {
		id, name, category, audience string
		def                          bool
		domains                      string
	}
	entries := []entry{
		{"oisd-big", "OISD Big", "ads", "general", true, "ads.example\nad.doubleclick.net\n"},
		{"hagezi-tif", "HaGeZi TIF Mini", "malware", "general", true, "malware.example\n"},
		{"hagezi-pro", "HaGeZi Multi PRO", "ads", "advanced", false, "pro.example\n"},
		{"hagezi-gambling", "HaGeZi Gambling", "gambling", "general", false, "gambling.example\n"},
		{"hagezi-nsfw", "HaGeZi NSFW", "adult", "general", false, "adult.example\n"},
	}
	manifest := lists.Manifest{Version: 1, UpdatedAt: "2026-01-02T03:04:05Z"}
	for _, e := range entries {
		file := e.id + ".domains"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(e.domains), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest.Lists = append(manifest.Lists, lists.ListMeta{
			ID: e.id, Name: e.name, Category: e.category, Audience: e.audience, Default: e.def, File: file,
		})
	}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func startFakeUpstream(t *testing.T) (string, *atomic.Bool) {
	t.Helper()
	sawECS := &atomic.Bool{}
	return startFakeUpstreamIP(t, "93.184.216.34", sawECS), sawECS
}

// startFakeUpstreamIP starts a UDP resolver that answers A queries with ip.
// sawECS, when non-nil, records whether a query carried EDNS Client Subnet.
func startFakeUpstreamIP(t *testing.T, ip string, sawECS *atomic.Bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake upstream: %v", err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		if sawECS != nil {
			if opt := req.IsEdns0(); opt != nil {
				for _, o := range opt.Option {
					if o.Option() == dns.EDNS0SUBNET {
						sawECS.Store(true)
					}
				}
			}
		}
		m := new(dns.Msg)
		m.SetReply(req)
		m.RecursionAvailable = true
		if len(req.Question) == 1 {
			q := req.Question[0]
			switch q.Qtype {
			case dns.TypeA:
				m.Answer = append(m.Answer, &dns.A{
					Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
					A:   net.ParseIP(ip).To4(),
				})
			case dns.TypeAAAA:
				m.Answer = append(m.Answer, &dns.AAAA{
					Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 300},
					AAAA: net.ParseIP("2001:db8::1"),
				})
			}
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	// Wait until the server answers.
	probe := &dns.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(2 * time.Second)
	for {
		m := new(dns.Msg)
		m.SetQuestion("ready.example.", dns.TypeA)
		if _, _, err := probe.Exchange(m, pc.LocalAddr().String()); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake upstream did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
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

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWithProviders(t, nil)
}

// newTestEnvWithProviders builds a test environment whose router has one
// single-upstream pool per entry in providerAddrs (provider id -> UDP address).
func newTestEnvWithProviders(t *testing.T, providerAddrs map[string]string) *testEnv {
	t.Helper()
	dir := t.TempDir()
	listsDir := writeListCatalog(t)
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().Unix()
	if _, err := st.CreateAccount("a1", "hash1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDevice(store.Device{
		ID: "p1", AccountID: "a1", Name: "Laptop", Icon: "laptop",
		Lists: []string{"oisd-big", "hagezi-tif"}, PresetID: "standard",
		PolicyModules: map[string]bool{"adult-content": false, "gambling": false, "social-apps": false},
	}, 3); err != nil {
		t.Fatal(err)
	}
	ls, err := lists.Open(listsDir)
	if err != nil {
		t.Fatalf("lists.Open: %v", err)
	}
	upAddr, sawECS := startFakeUpstream(t)
	providerTargets := make(map[string][]string, len(providerAddrs))
	for id, addr := range providerAddrs {
		providerTargets[id] = []string{"udp://" + addr}
	}
	router, err := dnsup.NewRouter([]string{"udp://" + upAddr}, providerTargets)
	if err != nil {
		t.Fatalf("dnsup.NewRouter: %v", err)
	}
	h := hub.New()
	ctx, cancel := context.WithCancel(context.Background())
	lg := NewLogger(st, h)
	lg.Start(ctx)
	t.Cleanup(func() {
		cancel()
		lg.Close()
	})
	return &testEnv{engine: NewEngine(st, ls, router, lg), store: st, logger: lg, hub: h, sawECS: sawECS, listsDir: listsDir}
}

func query(name string, qtype uint16) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	return m
}

func findAnswerA(m *dns.Msg) string {
	for _, rr := range m.Answer {
		if a, ok := rr.(*dns.A); ok {
			return a.A.String()
		}
	}
	return ""
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func (e *testEnv) deviceLogs(t *testing.T) []store.QueryEntry {
	t.Helper()
	page, err := e.store.ListQueries(store.Scope{AccountID: "a1", DeviceID: "p1"}, store.QueryFilter{Limit: 200}, time.Now().Unix())
	if err != nil {
		t.Fatalf("ListQueries: %v", err)
	}
	return page.Entries
}

func TestEngineBlockingForwardingAndLogging(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	eng := env.engine

	// Blocked A: 0.0.0.0, TTL 60, question echoed with original case.
	req := query("AD.DoubleClick.NET.", dns.TypeA)
	req.Id = 0x4242
	resp := eng.Handle(ctx, "p1", req, "doh")
	if resp == nil || resp.Rcode != dns.RcodeSuccess || resp.Id != 0x4242 || len(resp.Question) != 1 || resp.Question[0].Name != "AD.DoubleClick.NET." {
		t.Fatalf("blocked reply header = %+v", resp)
	}
	if len(resp.Answer) != 1 {
		t.Fatalf("blocked A answers = %v", resp.Answer)
	}
	a, ok := resp.Answer[0].(*dns.A)
	if !ok || a.A.String() != "0.0.0.0" || a.Hdr.Ttl != 60 || a.Hdr.Name != "AD.DoubleClick.NET." || a.Hdr.Class != dns.ClassINET {
		t.Fatalf("blocked A answer = %+v", resp.Answer[0])
	}
	if !resp.RecursionAvailable || resp.Authoritative || len(resp.Ns) != 0 || len(resp.Extra) != 0 {
		t.Errorf("blocked reply flags/authority = RA:%v AA:%v NS:%v Extra:%v", resp.RecursionAvailable, resp.Authoritative, resp.Ns, resp.Extra)
	}
	if len(resp.Answer[0].String()) == 0 {
		t.Error("answer must format")
	}

	// Blocked AAAA: :: with TTL 60.
	resp = eng.Handle(ctx, "p1", query("ad.doubleclick.net", dns.TypeAAAA), "doh")
	if len(resp.Answer) != 1 {
		t.Fatalf("blocked AAAA answers = %v", resp.Answer)
	}
	if aaaa, ok := resp.Answer[0].(*dns.AAAA); !ok || aaaa.AAAA.String() != "::" || aaaa.Hdr.Ttl != 60 {
		t.Fatalf("blocked AAAA = %+v", resp.Answer[0])
	}

	// Blocked HTTPS (type 65): NOERROR NODATA, no answers.
	resp = eng.Handle(ctx, "p1", query("sub.ads.example", dns.TypeHTTPS), "doh")
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 0 {
		t.Fatalf("blocked HTTPS = rcode %d answers %v", resp.Rcode, resp.Answer)
	}

	// Allowed query is forwarded and the upstream answer returned.
	resp = eng.Handle(ctx, "p1", query("example.org", dns.TypeA), "doh")
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 || findAnswerA(resp) != "93.184.216.34" {
		t.Fatalf("allowed reply = %+v", resp)
	}
	if resp.Answer[0].Header().Ttl != 300 {
		t.Errorf("allowed TTL = %d", resp.Answer[0].Header().Ttl)
	}
	resp = eng.Handle(ctx, "p1", query("example.org", dns.TypeAAAA), "doh")
	if len(resp.Answer) != 1 || resp.Answer[0].(*dns.AAAA).AAAA.String() != "2001:db8::1" {
		t.Fatalf("allowed AAAA = %+v", resp.Answer)
	}

	// Non-matching parent/suffix names are allowed.
	if resp = eng.Handle(ctx, "p1", query("notads.example", dns.TypeA), "doh"); findAnswerA(resp) != "93.184.216.34" {
		t.Errorf("notads.example should be allowed, got %+v", resp.Answer)
	}

	// EDNS client subnet must never reach the upstream; EDNS itself is fine.
	ecsReq := query("ecs.example", dns.TypeA)
	ecsReq.SetEdns0(1232, false)
	ecsReq.IsEdns0().Option = append(ecsReq.IsEdns0().Option, &dns.EDNS0_SUBNET{Code: dns.EDNS0SUBNET, Family: 1, SourceNetmask: 24, Address: net.ParseIP("203.0.113.9").To4()})
	resp = eng.Handle(ctx, "p1", ecsReq, "doh")
	if findAnswerA(resp) != "93.184.216.34" {
		t.Fatalf("EDNS query failed: %+v", resp)
	}
	if env.sawECS.Load() {
		t.Fatal("upstream received EDNS Client Subnet")
	}

	// Unknown profile -> REFUSED, never forwarded or logged.
	resp = eng.Handle(ctx, "does-not-exist", query("example.org", dns.TypeA), "doh")
	if resp == nil || resp.Rcode != dns.RcodeRefused {
		t.Fatalf("unknown profile reply = %+v", resp)
	}
	if env.engine.ProfileExists("p1") != true || env.engine.ProfileExists("nope") {
		t.Error("ProfileExists mismatch")
	}

	// Logs are written asynchronously: wait for the 7 logged queries (blocked
	// A/AAAA/HTTPS, allowed A/AAAA, notads.example, and the EDNS query).
	waitFor(t, "query logs", func() bool { return len(env.deviceLogs(t)) >= 7 })
	logs := env.deviceLogs(t)
	if len(logs) != 7 {
		t.Fatalf("expected 7 logs, got %d", len(logs))
	}
	var blocked, allowed *store.QueryEntry
	for i := range logs {
		e := &logs[i]
		if e.ProfileID != "p1" || e.DeviceID != "p1" || e.EventID == "" || e.Timestamp <= 0 || e.TsNs <= 0 || e.LatencyMs < 0 || e.RCode != 0 {
			t.Errorf("log entry has bad fields: %+v", e)
		}
		if e.Domain == "ad.doubleclick.net" && e.QueryType == "A" && e.Action == "blocked" && blocked == nil {
			blocked = e
		}
		if e.Domain == "example.org" && e.QueryType == "A" && e.Action == "allowed" && allowed == nil {
			allowed = e
		}
	}
	if blocked == nil || blocked.MatchedList != "OISD Big" {
		t.Errorf("blocked log = %+v", blocked)
	}
	if allowed == nil || allowed.MatchedList != "" {
		t.Errorf("allowed log = %+v", allowed)
	}
	// Uppercase input is normalized in the log.
	foundUpper := false
	for _, e := range logs {
		if e.Domain == "ad.doubleclick.net" && e.QueryType == "AAAA" && e.Action == "blocked" {
			foundUpper = true
		}
	}
	if !foundUpper {
		t.Errorf("AAAA blocked log missing: %+v", logs)
	}
}

func TestEngineHubPublishesLiveEvents(t *testing.T) {
	env := newTestEnv(t)
	ch, cancel := env.hub.SubscribeQueries([]string{"p:p1"})
	defer cancel()
	chAll, cancelAll := env.hub.SubscribeQueries([]string{"a:a1"})
	defer cancelAll()

	env.engine.Handle(context.Background(), "p1", query("live.example", dns.TypeA), "doh")

	select {
	case raw := <-ch:
		var e store.QueryEntry
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatalf("event JSON: %v (%s)", err, raw)
		}
		if e.Domain != "live.example" || e.Action != "allowed" || e.ProfileID != "p1" || e.QueryType != "A" || e.EventID != "db-1" || e.ID != 1 {
			t.Errorf("live event = %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no live query event received")
	}
	select {
	case raw := <-chAll:
		var e store.QueryEntry
		_ = json.Unmarshal(raw, &e)
		if e.Domain != "live.example" || e.ProfileID != "p1" {
			t.Errorf("account event = %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("account-key subscriber received no event")
	}
	// REST history uses the exact same event id as the live event.
	if got := env.deviceLogs(t); len(got) != 1 || got[0].EventID != "db-1" || got[0].ID != 1 {
		t.Errorf("stored entry = %+v", got)
	}
}

func TestEngineCustomRulesAndCacheInvalidation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	eng := env.engine

	if resp := eng.Handle(ctx, "p1", query("ad.doubleclick.net", dns.TypeA), "doh"); findAnswerA(resp) != "0.0.0.0" {
		t.Fatalf("expected ad.doubleclick.net blocked initially, got %+v", resp.Answer)
	}
	if resp := eng.Handle(ctx, "p1", query("gambling.example", dns.TypeA), "doh"); findAnswerA(resp) != "93.184.216.34" {
		t.Fatalf("gambling.example should be allowed before enabling the module, got %+v", resp.Answer)
	}

	upd, err := env.store.UpdateDeviceConfig("p1", "a1", store.DeviceConfig{
		Lists:         []string{"oisd-big", "hagezi-tif"},
		CustomRules:   "@@||ad.doubleclick.net^\n||allowed.example^",
		DNSProvider:   "automatic",
		PresetID:      "custom",
		PolicyModules: map[string]bool{"gambling": true, "adult-content": false, "social-apps": false},
	}, time.Now().Unix())
	if err != nil {
		t.Fatalf("UpdateDeviceConfig: %v", err)
	}
	// Before invalidation the cached policy is still in effect.
	if resp := eng.Handle(ctx, "p1", query("ad.doubleclick.net", dns.TypeA), "doh"); findAnswerA(resp) != "0.0.0.0" {
		t.Fatal("expected cached policy before invalidation")
	}
	eng.InvalidateProfile("p1")
	compiled, found := eng.ResolveProfile("p1")
	if !found || compiled.Version != upd.RulesVersion {
		t.Fatalf("ResolveProfile after invalidation = %+v, %v", compiled, found)
	}

	if resp := eng.Handle(ctx, "p1", query("ad.doubleclick.net", dns.TypeA), "doh"); findAnswerA(resp) != "93.184.216.34" {
		t.Errorf("custom allow rule should forward ad.doubleclick.net, got %+v", resp.Answer)
	}
	if resp := eng.Handle(ctx, "p1", query("sub.ad.doubleclick.net", dns.TypeA), "doh"); findAnswerA(resp) != "93.184.216.34" {
		t.Errorf("custom allow rule should cover subdomains, got %+v", resp.Answer)
	}
	if resp := eng.Handle(ctx, "p1", query("allowed.example", dns.TypeA), "doh"); findAnswerA(resp) != "0.0.0.0" {
		t.Errorf("custom block rule failed: %+v", resp.Answer)
	}
	if resp := eng.Handle(ctx, "p1", query("gambling.example", dns.TypeA), "doh"); findAnswerA(resp) != "0.0.0.0" {
		t.Errorf("gambling module should block gambling.example: %+v", resp.Answer)
	}
	if resp := eng.Handle(ctx, "p1", query("adult.example", dns.TypeA), "doh"); findAnswerA(resp) != "93.184.216.34" {
		t.Errorf("adult module is off, adult.example should be allowed: %+v", resp.Answer)
	}

	waitFor(t, "custom-rule logs", func() bool { return len(env.deviceLogs(t)) >= 8 })
	var customBlock, gamblingBlock, customAllow *store.QueryEntry
	for i := range env.deviceLogs(t) {
		e := &env.deviceLogs(t)[i]
		switch {
		case e.Domain == "allowed.example" && e.Action == "blocked":
			customBlock = e
		case e.Domain == "gambling.example" && e.Action == "blocked":
			gamblingBlock = e
		case e.Domain == "ad.doubleclick.net" && e.Action == "allowed":
			customAllow = e
		}
	}
	if customBlock == nil || customBlock.MatchedList != "Custom rule" {
		t.Errorf("custom block log = %+v", customBlock)
	}
	if gamblingBlock == nil || gamblingBlock.MatchedList != "HaGeZi Gambling" {
		t.Errorf("gambling block log = %+v", gamblingBlock)
	}
	if customAllow == nil || customAllow.MatchedList != "" {
		t.Errorf("custom allow log = %+v", customAllow)
	}

	// InvalidateAll drops every cached profile.
	eng.InvalidateAll()
	if c2, ok := eng.ResolveProfile("p1"); !ok || c2.Version != upd.RulesVersion {
		t.Errorf("ResolveProfile after InvalidateAll = %+v, %v", c2, ok)
	}
}

func TestEngineDNSProviderRoutingAndFallback(t *testing.T) {
	env := newTestEnvWithProviders(t, map[string]string{
		"privacy":     startFakeUpstreamIP(t, "203.0.113.10", nil),
		"security":    startFakeUpstreamIP(t, "203.0.113.20", nil),
		"performance": startFakeUpstreamIP(t, "203.0.113.30", nil),
		"filtering":   closedUDPAddr(t), // configured but unreachable
	})
	ctx := context.Background()
	eng := env.engine

	setProvider := func(provider string) {
		t.Helper()
		_, err := env.store.UpdateDeviceConfig("p1", "a1", store.DeviceConfig{
			Lists:         []string{"oisd-big", "hagezi-tif"},
			DNSProvider:   provider,
			PresetID:      "standard",
			PolicyModules: map[string]bool{"adult-content": false, "gambling": false, "social-apps": false},
		}, time.Now().Unix())
		if err != nil {
			t.Fatalf("UpdateDeviceConfig(%q): %v", provider, err)
		}
		eng.InvalidateProfile("p1")
	}

	// Each provider routes allowed queries to its own pool.
	for provider, wantIP := range map[string]string{
		"privacy":     "203.0.113.10",
		"security":    "203.0.113.20",
		"performance": "203.0.113.30",
	} {
		setProvider(provider)
		if got := findAnswerA(eng.Handle(ctx, "p1", query("allowed.example", dns.TypeA), "doh")); got != wantIP {
			t.Errorf("provider %s: answer = %q, want %q", provider, got, wantIP)
		}
		if got := eng.ProviderPool(provider); got != dnsup.PoolDedicated {
			t.Errorf("ProviderPool(%s) = %q, want %q", provider, got, dnsup.PoolDedicated)
		}
		// Filtering precedence is unchanged: blocked domains never reach a pool.
		if got := findAnswerA(eng.Handle(ctx, "p1", query("ad.doubleclick.net", dns.TypeA), "doh")); got != "0.0.0.0" {
			t.Errorf("provider %s: blocked answer = %q, want 0.0.0.0", provider, got)
		}
	}

	// A provider whose pool is unreachable falls back to the default pool.
	setProvider("filtering")
	resp := eng.Handle(ctx, "p1", query("fallback.example", dns.TypeA), "doh")
	if got := findAnswerA(resp); got != "93.184.216.34" {
		t.Fatalf("filtering fallback answer = %q, want the default upstream answer", got)
	}
	if got := eng.ProviderPool("filtering"); got != dnsup.PoolFallback {
		t.Errorf("ProviderPool(filtering) = %q, want %q", got, dnsup.PoolFallback)
	}
	// Its next query still resolves through the default pool during the cooldown.
	if got := findAnswerA(eng.Handle(ctx, "p1", query("fallback2.example", dns.TypeA), "doh")); got != "93.184.216.34" {
		t.Errorf("second filtering query = %q, want the default upstream answer", got)
	}

	// automatic and empty/unknown provider values use the default pool directly.
	for _, provider := range []string{"automatic", "", "legacy-unknown"} {
		setProvider(provider)
		resp := eng.Handle(ctx, "p1", query("default.example", dns.TypeA), "doh")
		if got := findAnswerA(resp); got != "93.184.216.34" {
			t.Errorf("provider %q: answer = %q, want the default upstream answer", provider, got)
		}
		if got := eng.ProviderPool(provider); got != dnsup.PoolDefault {
			t.Errorf("ProviderPool(%q) = %q, want %q", provider, got, dnsup.PoolDefault)
		}
	}

	// A deployment with no provider pools at all sends every provider to the
	// default pool (the "provider unset" fallback).
	plain := newTestEnv(t)
	if got := plain.engine.ProviderPool("privacy"); got != dnsup.PoolDefault {
		t.Errorf("unconfigured provider state = %q, want %q", got, dnsup.PoolDefault)
	}
	if got := findAnswerA(plain.engine.Handle(ctx, "p1", query("unset.example", dns.TypeA), "doh")); got != "93.184.216.34" {
		t.Errorf("unconfigured provider answer = %q, want the default upstream answer", got)
	}
}

func TestProfileFromSNI(t *testing.T) {
	cases := []struct {
		sni, suffix, want string
	}{
		{"p12345.dns.nullroute.example", "dns.nullroute.example", "p12345"},
		// SNI is case-insensitive DNS text, so profiles come back lowercase.
		{"P12345.DNS.NULLROUTE.EXAMPLE.", "dns.nullroute.example", "p12345"},
		{"abc-DEF_9.dns.nullroute.example", "dns.nullroute.example", "abc-def_9"},
		{"a.b.dns.nullroute.example", "dns.nullroute.example", ""},
		{"p12345.other.example", "dns.nullroute.example", ""},
		{"dns.nullroute.example", "dns.nullroute.example", ""},
		{".dns.nullroute.example", "dns.nullroute.example", ""},
		{"p12345.evil-dns.nullroute.example", "dns.nullroute.example", ""},
		{"p12345.dns.nullroute.example", "", ""},
		{"", "dns.nullroute.example", ""},
		{"-bad.dns.nullroute.example", "dns.nullroute.example", ""},
	}
	for _, tc := range cases {
		if got := ProfileFromSNI(tc.sni, tc.suffix); got != tc.want {
			t.Errorf("ProfileFromSNI(%q, %q) = %q, want %q", tc.sni, tc.suffix, got, tc.want)
		}
	}
}

func TestDoHHandler(t *testing.T) {
	env := newTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.engine.ServeDoH(w, r, strings.TrimPrefix(r.URL.Path, "/dns-query/"))
	}))
	defer srv.Close()

	packQuery := func(name string, qtype uint16) []byte {
		q := new(dns.Msg)
		q.SetQuestion(dns.Fqdn(name), qtype)
		wire, err := q.Pack()
		if err != nil {
			t.Fatal(err)
		}
		return wire
	}
	do := func(method, path string, body []byte, contentType string) (*http.Response, []byte) {
		req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp, data
	}

	// POST application/dns-message: blocked answer.
	resp, body := do(http.MethodPost, "/dns-query/p1", packQuery("ad.doubleclick.net", dns.TypeA), "application/dns-message")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST status = %d body=%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/dns-message" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("nosniff header missing")
	}
	out := new(dns.Msg)
	if err := out.Unpack(body); err != nil {
		t.Fatalf("unpack DoH answer: %v", err)
	}
	if findAnswerA(out) != "0.0.0.0" || out.Rcode != dns.RcodeSuccess {
		t.Fatalf("DoH blocked answer = %+v", out)
	}
	if resp.Header.Get("Content-Length") != fmt.Sprint(len(body)) {
		t.Errorf("Content-Length = %q, want %d", resp.Header.Get("Content-Length"), len(body))
	}

	// Content-Type with charset parameter is accepted.
	resp, body = do(http.MethodPost, "/dns-query/p1", packQuery("example.org", dns.TypeA), "application/dns-message; charset=utf-8")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST charset status = %d body=%s", resp.StatusCode, body)
	}
	out = new(dns.Msg)
	_ = out.Unpack(body)
	if findAnswerA(out) != "93.184.216.34" {
		t.Fatalf("DoH allowed answer = %+v", out)
	}

	// GET ?dns=<base64url> (unpadded and padded both accepted).
	wire := packQuery("ad.doubleclick.net", dns.TypeA)
	for _, enc := range []string{base64.RawURLEncoding.EncodeToString(wire), base64.URLEncoding.EncodeToString(wire)} {
		resp, body = do(http.MethodGet, "/dns-query/p1?dns="+enc, nil, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET status = %d body=%s", resp.StatusCode, body)
		}
		out = new(dns.Msg)
		if err := out.Unpack(body); err != nil || findAnswerA(out) != "0.0.0.0" {
			t.Fatalf("GET answer = %+v, err %v", out.Answer, err)
		}
	}

	// Error handling.
	checks := []struct {
		name       string
		method     string
		path       string
		body       []byte
		ct         string
		wantStatus int
	}{
		{"method not allowed", http.MethodPut, "/dns-query/p1", nil, "", http.StatusMethodNotAllowed},
		{"unknown profile", http.MethodGet, "/dns-query/nope?dns=" + base64.RawURLEncoding.EncodeToString(wire), nil, "", http.StatusNotFound},
		{"invalid profile", http.MethodGet, "/dns-query/bad%20id?dns=" + base64.RawURLEncoding.EncodeToString(wire), nil, "", http.StatusBadRequest},
		{"missing dns param", http.MethodGet, "/dns-query/p1", nil, "", http.StatusBadRequest},
		{"bad base64", http.MethodGet, "/dns-query/p1?dns=!!!not-base64!!!", nil, "", http.StatusBadRequest},
		{"wrong content type", http.MethodPost, "/dns-query/p1", wire, "text/plain", http.StatusUnsupportedMediaType},
		{"missing content type", http.MethodPost, "/dns-query/p1", wire, "", http.StatusUnsupportedMediaType},
		{"short body", http.MethodPost, "/dns-query/p1", []byte("abc"), "application/dns-message", http.StatusBadRequest},
		{"garbled message", http.MethodPost, "/dns-query/p1", []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff}, "application/dns-message", http.StatusBadRequest},
	}
	for _, tc := range checks {
		resp, body := do(tc.method, tc.path, tc.body, tc.ct)
		if resp.StatusCode != tc.wantStatus {
			t.Errorf("%s: status = %d, want %d (body %q)", tc.name, resp.StatusCode, tc.wantStatus, body)
		}
		if tc.wantStatus == http.StatusMethodNotAllowed && resp.Header.Get("Allow") != "GET, POST" {
			t.Errorf("Allow header = %q", resp.Header.Get("Allow"))
		}
	}

	// A DNS response (QR=1) must not be accepted as a query.
	qr := new(dns.Msg)
	qr.SetQuestion("example.org.", dns.TypeA)
	qr.Response = true
	qrWire, _ := qr.Pack()
	if resp, _ := do(http.MethodPost, "/dns-query/p1", qrWire, "application/dns-message"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("QR=1 query status = %d, want 400", resp.StatusCode)
	}

	// Oversized body is rejected with 413.
	big := bytes.Repeat([]byte{0}, 70*1024)
	if resp, _ := do(http.MethodPost, "/dns-query/p1", big, "application/dns-message"); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body status = %d, want 413", resp.StatusCode)
	}

	// Non-standard message (no question) is forwarded rather than filtered.
	empty := make([]byte, 12)
	empty[0], empty[1] = 0xab, 0xcd
	if resp, body := do(http.MethodPost, "/dns-query/p1", empty, "application/dns-message"); resp.StatusCode != http.StatusOK {
		t.Errorf("empty-question forward status = %d body=%q", resp.StatusCode, body)
	}
}

// silence unused import if policy is referenced only in future edits
var _ = policy.PresetStandard

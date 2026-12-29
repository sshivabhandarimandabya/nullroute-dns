package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"nullroutedns/server/internal/config"
	"nullroutedns/server/internal/dnssrv"
	"nullroutedns/server/internal/dnsup"
	"nullroutedns/server/internal/hub"
	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/store"
)

// ── Test environment ────────────────────────────────────────────────────────

type testAPI struct {
	srv    *httptest.Server
	cfg    config.Config
	st     *store.Store
	engine *dnssrv.Engine
	logger *dnssrv.Logger
	hub    *hub.Hub
	sawECS *atomic.Bool

	defaultHost string // resolver label of the default pool
	privacyHost string // resolver label of the dedicated privacy pool
}

func writeAPICatalog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	type entry struct {
		id, name, category, audience string
		def                          bool
		domains                      string
	}
	entries := []entry{
		{"oisd-big", "OISD Big", "ads", "general", true, "ad.doubleclick.net\nads.example\nblocked.example\n"},
		{"hagezi-tif", "HaGeZi TIF Mini", "malware", "general", true, "malware.example\n"},
		{"firebog-adguard", "AdGuard DNS filter", "ads", "general", false, "firebog.example\n"},
		{"hagezi-pro", "HaGeZi Multi PRO", "ads", "advanced", false, "pro.example\n"},
		{"hagezi-gambling", "HaGeZi Gambling", "gambling", "general", false, "gambling.example\n"},
		{"hagezi-nsfw", "HaGeZi NSFW", "adult", "general", false, "adult.example\n"},
		{"hagezi-social", "HaGeZi Social Networks", "social", "general", false, "social.example\n"},
	}
	manifest := lists.Manifest{Version: 1, UpdatedAt: time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)}
	for _, e := range entries {
		file := e.id + ".domains"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(e.domains), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest.Lists = append(manifest.Lists, lists.ListMeta{
			ID: e.id, Name: e.name, Description: e.name + " description", Category: e.category,
			Audience: e.audience, Default: e.def, File: file, ProjectURL: "https://lists.example/" + e.id,
		})
	}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func startAPIUpstream(t *testing.T) (string, *atomic.Bool) {
	t.Helper()
	sawECS := &atomic.Bool{}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake upstream: %v", err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		if opt := req.IsEdns0(); opt != nil {
			for _, o := range opt.Option {
				if o.Option() == dns.EDNS0SUBNET {
					sawECS.Store(true)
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
					A:   net.ParseIP("93.184.216.34").To4(),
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
	return pc.LocalAddr().String(), sawECS
}

func newTestAPI(t *testing.T) *testAPI {
	t.Helper()
	dir := t.TempDir()
	listsDir := writeAPICatalog(t)
	st, err := store.Open(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ls, err := lists.Open(listsDir)
	if err != nil {
		t.Fatalf("lists.Open: %v", err)
	}
	upAddr, sawECS := startAPIUpstream(t)
	// Privacy has a dedicated pool on a second fake resolver so /api/policy
	// can show a dedicated pool, its resolvers, and providers that use the
	// default pool.
	privacyAddr, _ := startAPIUpstream(t)
	router, err := dnsup.NewRouter([]string{"udp://" + upAddr}, map[string][]string{
		"privacy": {"udp://" + privacyAddr},
	})
	if err != nil {
		t.Fatalf("dnsup.NewRouter: %v", err)
	}
	h := hub.New()
	ctx, cancel := context.WithCancel(context.Background())
	lg := dnssrv.NewLogger(st, h)
	lg.Start(ctx)
	t.Cleanup(func() {
		cancel()
		lg.Close()
	})
	engine := dnssrv.NewEngine(st, ls, router, lg)

	cfg := config.Config{
		Brand:               "NullRoute DNS",
		ListenAddr:          "127.0.0.1:0",
		DBPath:              filepath.Join(dir, "api.db"),
		ListsDir:            listsDir,
		WebDir:              filepath.Join(dir, "web-missing"),
		PublicURL:           "http://example.test",
		DoHBaseURL:          "https://dns.test",
		DoTHostnameSuffix:   "dns.test",
		DoHHosts:            []string{"dns.test"},
		ReleaseRepo:         "acme/nullroutedns",
		LatestClientVersion: "v1.2.3",
		KeyPepper:           []byte("0123456789abcdef0123456789abcdef"),
		QueryRetentionHours: 24,
		SessionTTLDays:      30,
		DeviceLimit:         3,
		CustomRulesLimit:    1000,
		ReloadInterval:      time.Minute,
	}
	srv := httptest.NewServer(New(cfg, st, ls, engine, h).Handler())
	t.Cleanup(srv.Close)
	return &testAPI{srv: srv, cfg: cfg, st: st, engine: engine, logger: lg, hub: h, sawECS: sawECS, defaultHost: upAddr, privacyHost: privacyAddr}
}

func TestPolicyPoolResolvers(t *testing.T) {
	e := newTestAPI(t)
	type policyOut struct {
		DNSProviders []struct {
			ID        string   `json:"id"`
			Pool      string   `json:"pool"`
			Resolvers []string `json:"resolvers"`
		} `json:"dns_providers"`
	}

	// Anonymous visitors (landing pages) see no resolver addresses.
	anon := newSessionClient(t)
	resp, body := doReq(t, anon, http.MethodGet, e.srv.URL+"/api/policy", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	for _, p := range decodeBody[policyOut](t, body).DNSProviders {
		if len(p.Resolvers) != 0 {
			t.Errorf("anonymous policy exposes resolvers for %q: %v", p.ID, p.Resolvers)
		}
	}

	// Signed-in accounts see the resolvers their queries use right now.
	a := e.createAccount(t)
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/policy", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	pol := decodeBody[policyOut](t, body)
	if len(pol.DNSProviders) != 5 {
		t.Fatalf("policy providers = %+v", pol.DNSProviders)
	}
	wantHost := map[string]string{
		"automatic":   e.defaultHost,
		"privacy":     e.privacyHost,
		"security":    e.defaultHost,
		"performance": e.defaultHost,
		"filtering":   e.defaultHost,
	}
	for _, p := range pol.DNSProviders {
		if !reflect.DeepEqual(p.Resolvers, []string{wantHost[p.ID]}) {
			t.Errorf("policy provider %q resolvers = %v, want [%s]", p.ID, p.Resolvers, wantHost[p.ID])
		}
	}
}

// ── HTTP helpers ────────────────────────────────────────────────────────────

func newSessionClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 10 * time.Second}
}

func doReq(t *testing.T, hc *http.Client, method, url string, body []byte, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, url, err)
	}
	return resp, data
}

func doJSON(t *testing.T, hc *http.Client, method, url string, payload any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
	}
	h := map[string]string{"Content-Type": "application/json"}
	for k, v := range headers {
		h[k] = v
	}
	return doReq(t, hc, method, url, body, h)
}

func mustStatus(t *testing.T, resp *http.Response, body []byte, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d; body: %s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, want, body)
	}
}

func decodeBody[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode JSON: %v; body: %s", err, body)
	}
	return v
}

type testAccount struct {
	ID       string
	Key      string
	DeviceID string
	hc       *http.Client
}

func (e *testAPI) createAccount(t *testing.T) testAccount {
	t.Helper()
	hc := newSessionClient(t)
	resp, body := doJSON(t, hc, http.MethodPost, e.srv.URL+"/api/account", nil, nil)
	mustStatus(t, resp, body, http.StatusCreated)
	out := decodeBody[struct {
		AccountID string `json:"account_id"`
		DeviceID  string `json:"device_id"`
		ProfileID string `json:"profile_id"`
		Token     string `json:"token"`
		CreatedAt int64  `json:"created_at"`
	}](t, body)
	if out.AccountID == "" || out.DeviceID == "" || out.Token == "" || out.CreatedAt <= 0 {
		t.Fatalf("incomplete account response: %s", body)
	}
	if out.ProfileID != out.DeviceID {
		t.Fatalf("profile_id %q != device_id %q", out.ProfileID, out.DeviceID)
	}
	if got := len(strings.Split(out.Token, "-")); got != 4 {
		t.Fatalf("token %q is not 4 words", out.Token)
	}
	var sess *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			sess = c
		}
	}
	if sess == nil || sess.Value == "" {
		t.Fatalf("missing session cookie; cookies=%v", resp.Cookies())
	}
	if !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode || sess.Path != "/" || sess.Secure || sess.MaxAge != 30*86400 {
		t.Errorf("session cookie attributes = %+v", sess)
	}
	return testAccount{ID: out.AccountID, Key: out.Token, DeviceID: out.DeviceID, hc: hc}
}

func doDoH(t *testing.T, base, path, hostHeader, name string, qtype uint16) (*http.Response, *dns.Msg) {
	t.Helper()
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(name), qtype)
	wire, err := q.Pack()
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/dns-message")
	if hostHeader != "" {
		req.Host = hostHeader
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DoH %s: %v", name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	msg := new(dns.Msg)
	if resp.StatusCode == http.StatusOK {
		if err := msg.Unpack(body); err != nil {
			t.Fatalf("unpack DoH response: %v (body %q)", err, body)
		}
	}
	return resp, msg
}

func answerA(m *dns.Msg) string {
	if m == nil {
		return ""
	}
	for _, rr := range m.Answer {
		if a, ok := rr.(*dns.A); ok {
			return a.A.String()
		}
	}
	return ""
}

func answerAAAA(m *dns.Msg) string {
	if m == nil {
		return ""
	}
	for _, rr := range m.Answer {
		if a, ok := rr.(*dns.AAAA); ok {
			return a.AAAA.String()
		}
	}
	return ""
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

type sseReader struct {
	lines chan string
	close func()
}

func openSSE(t *testing.T, hc *http.Client, url string, headers map[string]string) *sseReader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("SSE %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("SSE %s: status %d body %s", url, resp.StatusCode, data)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("SSE Content-Type = %q", ct)
	}
	sr := &sseReader{lines: make(chan string, 256)}
	sr.close = func() {
		cancel()
		_ = resp.Body.Close()
	}
	t.Cleanup(sr.close)
	go func() {
		defer close(sr.lines)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			sr.lines <- sc.Text()
		}
	}()
	return sr
}

func (s *sseReader) expectLine(t *testing.T, timeout time.Duration, want string) {
	t.Helper()
	select {
	case line, ok := <-s.lines:
		if !ok {
			t.Fatalf("SSE stream closed before line %q", want)
		}
		if line != want {
			t.Fatalf("SSE first line = %q, want %q", line, want)
		}
	case <-time.After(timeout):
		t.Fatalf("timeout waiting for SSE line %q", want)
	}
}

// nextData waits for a `data: ` line whose payload satisfies match.
func (s *sseReader) nextData(t *testing.T, timeout time.Duration, match func(string) bool) string {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				t.Fatal("SSE stream closed while waiting for data")
			}
			if strings.HasPrefix(line, "data: ") {
				payload := strings.TrimPrefix(line, "data: ")
				if match(payload) {
					return payload
				}
			}
		case <-deadline:
			t.Fatal("timeout waiting for SSE data")
		}
	}
}

// ── Public endpoints ────────────────────────────────────────────────────────

func TestPublicEndpoints(t *testing.T) {
	e := newTestAPI(t)
	anon := newSessionClient(t)

	resp, body := doReq(t, anon, http.MethodGet, e.srv.URL+"/api/config", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	cfg := decodeBody[map[string]any](t, body)
	if cfg["brand"] != "NullRoute DNS" || cfg["doh_url_base"] != "https://dns.test" || cfg["public_url"] != "http://example.test" {
		t.Errorf("config = %v", cfg)
	}
	if cfg["device_limit"] != float64(3) || cfg["custom_rules_limit"] != float64(1000) || cfg["query_retention_hours"] != float64(24) {
		t.Errorf("config limits = %v", cfg)
	}
	if cfg["client_version"] != "v1.2.3" || cfg["release_repo"] != "acme/nullroutedns" || cfg["dot_enabled"] != false || cfg["dot_hostname_suffix"] != "dns.test" {
		t.Errorf("config client fields = %v", cfg)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		resp.Header.Get("X-Frame-Options") != "DENY" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("security headers = %v", resp.Header)
	}

	// Filter-list catalog.
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/lists", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	listsOut := decodeBody[struct {
		Lists []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Category   string `json:"category"`
			Audience   string `json:"audience"`
			Default    bool   `json:"default"`
			Domains    int    `json:"domains"`
			File       string `json:"file"`
			SourceType string `json:"source_type"`
			ProjectURL string `json:"project_url"`
		} `json:"lists"`
		UpdatedAt    string `json:"updated_at"`
		TotalDomains int    `json:"total_domains"`
		Stale        bool   `json:"stale"`
	}](t, body)
	if len(listsOut.Lists) != 7 || listsOut.TotalDomains != 9 || listsOut.UpdatedAt == "" || listsOut.Stale {
		t.Errorf("lists response = %+v", listsOut)
	}
	defaults := []string{}
	for _, l := range listsOut.Lists {
		if l.Default {
			defaults = append(defaults, l.ID)
		}
		if l.Name == "" || l.File != l.ID+".domains" || l.Domains <= 0 || l.ProjectURL == "" {
			t.Errorf("list entry incomplete: %+v", l)
		}
	}
	if strings.Join(defaults, ",") != "oisd-big,hagezi-tif" {
		t.Errorf("default lists = %v", defaults)
	}

	// Policy presets and modules.
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/policy", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	pol := decodeBody[struct {
		Presets []struct {
			ID      string   `json:"id"`
			Label   string   `json:"label"`
			ListIDs []string `json:"list_ids"`
		} `json:"presets"`
		Modules []struct {
			ID      string   `json:"id"`
			Label   string   `json:"label"`
			ListIDs []string `json:"list_ids"`
		} `json:"modules"`
		DNSProviders []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Pool  string `json:"pool"`
		} `json:"dns_providers"`
		CustomRulesLimit    int `json:"custom_rules_limit"`
		DeviceLimit         int `json:"device_limit"`
		QueryRetentionHours int `json:"query_retention_hours"`
	}](t, body)
	if len(pol.Presets) != 3 || len(pol.Modules) != 3 || len(pol.DNSProviders) != 5 {
		t.Fatalf("policy shape = %+v", pol)
	}
	if pol.Presets[0].ID != "standard" || strings.Join(pol.Presets[0].ListIDs, ",") != "oisd-big,hagezi-tif" {
		t.Errorf("standard preset = %+v", pol.Presets[0])
	}
	if pol.Presets[1].ID != "family" || strings.Join(pol.Presets[1].ListIDs, ",") != "oisd-big,hagezi-tif,firebog-adguard" {
		t.Errorf("family preset = %+v", pol.Presets[1])
	}
	if pol.Presets[2].ID != "strict" || len(pol.Presets[2].ListIDs) != 7 {
		t.Errorf("strict preset = %+v", pol.Presets[2])
	}
	moduleLists := map[string]string{}
	for _, m := range pol.Modules {
		moduleLists[m.ID] = strings.Join(m.ListIDs, ",")
	}
	if moduleLists["adult-content"] != "hagezi-nsfw" || moduleLists["gambling"] != "hagezi-gambling" || moduleLists["social-apps"] != "hagezi-social" {
		t.Errorf("module lists = %v", moduleLists)
	}
	if pol.CustomRulesLimit != 1000 || pol.DeviceLimit != 3 || pol.QueryRetentionHours != 24 || pol.DNSProviders[0].ID != "automatic" {
		t.Errorf("policy limits/providers = %+v", pol)
	}
	wantPools := map[string]string{"automatic": "default", "privacy": "dedicated", "security": "default", "performance": "default", "filtering": "default"}
	for _, p := range pol.DNSProviders {
		if wantPools[p.ID] == "" || p.Pool != wantPools[p.ID] {
			t.Errorf("policy provider %q pool = %q, want %q", p.ID, p.Pool, wantPools[p.ID])
		}
		if p.Label == "" {
			t.Errorf("policy provider %q has no label", p.ID)
		}
	}

	// Public proof aggregates.
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/public/proof", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	proof := decodeBody[map[string]any](t, body)
	for _, key := range []string{"blocked_queries", "blocked_queries_label", "window_days", "total_accounts", "service_healthy", "generated_at"} {
		if _, ok := proof[key]; !ok {
			t.Errorf("proof missing %q: %v", key, proof)
		}
	}
	if proof["blocked_queries"] != float64(0) || proof["window_days"] != float64(90) || proof["service_healthy"] != true || proof["total_accounts"] != float64(0) {
		t.Errorf("proof = %v", proof)
	}

	// Health, version, installers.
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/healthz", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	if h := decodeBody[map[string]any](t, body); h["status"] != "ok" {
		t.Errorf("health = %v", h)
	}
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/health", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)

	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/client/version", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	if string(body) != "1.2.3\n" {
		t.Errorf("client version body = %q", body)
	}

	for _, tc := range []struct{ path, extra string }{
		{"/install.sh", "#!/bin/sh"}, {"/install.ps1", "param("},
	} {
		resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+tc.path, nil, nil)
		mustStatus(t, resp, body, http.StatusOK)
		text := string(body)
		for _, want := range []string{"https://dns.test", "http://example.test", "acme/nullroutedns", "v1.2.3", tc.extra} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not contain %q", tc.path, want)
			}
		}
		for _, leftover := range []string{"__RELEASE_REPO__", "__DOH_BASE__", "__API_BASE__", "__LATEST_VERSION__"} {
			if strings.Contains(text, leftover) {
				t.Errorf("%s still contains template placeholder %s", tc.path, leftover)
			}
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s Cache-Control = %q", tc.path, resp.Header.Get("Cache-Control"))
		}
	}

	// Unknown API route is JSON 404; SPA root falls back to a build hint when
	// WEB_DIR is missing.
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/does-not-exist", nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	if m := decodeBody[map[string]string](t, body); m["error"] != "Not found" {
		t.Errorf("unknown api body = %v", m)
	}
	resp, body = doReq(t, anon, http.MethodGet, e.srv.URL+"/", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), "NullRoute DNS API is running") {
		t.Errorf("root fallback body = %q", body)
	}
	_ = e
}

// ── Account creation, login, devices ────────────────────────────────────────

func TestAccountLifecycle(t *testing.T) {
	e := newTestAPI(t)
	a := e.createAccount(t)

	// Fresh account: one device with Standard defaults.
	resp, body := doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	devices := decodeBody[[]store.Device](t, body)
	if len(devices) != 1 {
		t.Fatalf("devices = %+v", devices)
	}
	d := devices[0]
	if d.ID != a.DeviceID || d.ProfileID != a.DeviceID || d.AccountID != a.ID || d.Name != "My Device" || d.Icon != "desktop" {
		t.Errorf("first device identity = %+v", d)
	}
	if strings.Join(d.Lists, ",") != "oisd-big,hagezi-tif" || d.PresetID != "standard" || d.DNSProvider != "automatic" || d.CustomRules != "" {
		t.Errorf("first device config = %+v", d)
	}
	if d.RulesVersion != 1 || d.RulesUpdatedAt != d.CreatedAt || d.CreatedAt <= 0 {
		t.Errorf("first device rules/version = %+v", d)
	}
	if len(d.PolicyModules) != 3 || d.PolicyModules["adult-content"] || d.PolicyModules["gambling"] || d.PolicyModules["social-apps"] {
		t.Errorf("first device modules = %+v", d.PolicyModules)
	}

	// Login with a sloppily formatted key (upper case, spaced, padded).
	login := newSessionClient(t)
	spaced := "  " + strings.ToUpper(strings.ReplaceAll(a.Key, "-", " - ")) + "  "
	resp, body = doJSON(t, login, http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": spaced}, nil)
	mustStatus(t, resp, body, http.StatusOK)
	authOut := decodeBody[struct {
		AccountID string         `json:"account_id"`
		PrimaryID string         `json:"primary_id"`
		ProfileID string         `json:"profile_id"`
		Devices   []store.Device `json:"devices"`
	}](t, body)
	if authOut.AccountID != a.ID || authOut.PrimaryID != a.DeviceID || authOut.ProfileID != a.DeviceID || len(authOut.Devices) != 1 {
		t.Errorf("auth response = %+v", authOut)
	}
	hasCookie := false
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName && c.Value != "" && c.HttpOnly {
			hasCookie = true
		}
	}
	if !hasCookie {
		t.Error("login did not set a session cookie")
	}

	// Unknown and malformed keys.
	resp, body = doJSON(t, newSessionClient(t), http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": "1234 5678 9012 3456"}, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	if m := decodeBody[map[string]string](t, body); m["error"] != "Account not found" {
		t.Errorf("unknown key error = %v", m)
	}
	resp, body = doJSON(t, newSessionClient(t), http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": "not a key"}, nil)
	mustStatus(t, resp, body, http.StatusBadRequest)
	resp, body = doReq(t, newSessionClient(t), http.MethodPost, e.srv.URL+"/api/auth", []byte("{"), map[string]string{"Content-Type": "application/json"})
	mustStatus(t, resp, body, http.StatusBadRequest)
	if m := decodeBody[map[string]string](t, body); m["error"] != "invalid JSON body" {
		t.Errorf("malformed JSON error = %v", m)
	}

	// Logout invalidates only that session.
	resp, body = doReq(t, login, http.MethodPost, e.srv.URL+"/api/logout", nil, nil)
	mustStatus(t, resp, body, http.StatusNoContent)
	resp, body = doReq(t, login, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)
	if m := decodeBody[map[string]string](t, body); m["error"] != "Unauthorized" {
		t.Errorf("unauthorized error = %v", m)
	}
	// The creator's session is independent.
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)

	// Cross-account isolation and account deletion.
	b := e.createAccount(t)
	resp, body = doReq(t, b.hc, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusForbidden)
	resp, body = doReq(t, b.hc, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/stats", nil, nil)
	mustStatus(t, resp, body, http.StatusForbidden)
	resp, body = doReq(t, b.hc, http.MethodDelete, e.srv.URL+"/api/account/"+a.ID, nil, nil)
	mustStatus(t, resp, body, http.StatusForbidden)
	resp, body = doReq(t, b.hc, http.MethodDelete, e.srv.URL+"/api/account/"+b.ID, nil, nil)
	mustStatus(t, resp, body, http.StatusNoContent)
	resp, body = doReq(t, b.hc, http.MethodGet, e.srv.URL+"/api/account/"+b.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)
	resp, body = doJSON(t, newSessionClient(t), http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": b.Key}, nil)
	mustStatus(t, resp, body, http.StatusNotFound)

	// An anonymous request can never reach device data.
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)

	// Device creation up to the limit of three.
	resp, body = doJSON(t, a.hc, http.MethodPost, e.srv.URL+"/api/account/"+a.ID+"/devices", map[string]string{"name": "Phone", "icon": "phone"}, nil)
	mustStatus(t, resp, body, http.StatusCreated)
	phone := decodeBody[store.Device](t, body)
	if phone.ID == a.DeviceID || phone.ProfileID != phone.ID || phone.AccountID != a.ID || phone.Name != "Phone" || phone.Icon != "phone" {
		t.Errorf("created device = %+v", phone)
	}
	if strings.Join(phone.Lists, ",") != "oisd-big,hagezi-tif" || phone.PresetID != "standard" || phone.RulesVersion != 1 {
		t.Errorf("created device defaults = %+v", phone)
	}
	resp, body = doJSON(t, a.hc, http.MethodPost, e.srv.URL+"/api/account/"+a.ID+"/devices", map[string]string{"name": "TV", "icon": "tv"}, nil)
	mustStatus(t, resp, body, http.StatusCreated)
	resp, body = doJSON(t, a.hc, http.MethodPost, e.srv.URL+"/api/account/"+a.ID+"/devices", map[string]string{"name": "Tablet", "icon": "tablet"}, nil)
	mustStatus(t, resp, body, http.StatusConflict)
	limitErr := decodeBody[map[string]string](t, body)
	if limitErr["code"] != "device_limit_reached" || !strings.Contains(limitErr["error"], "3 device profiles") {
		t.Errorf("device limit error = %v", limitErr)
	}
	for _, bad := range []map[string]string{
		{"name": "X", "icon": "toaster"}, {"name": "   ", "icon": "phone"}, {"name": strings.Repeat("n", 61), "icon": "phone"},
	} {
		resp, body = doJSON(t, a.hc, http.MethodPost, e.srv.URL+"/api/account/"+a.ID+"/devices", bad, nil)
		mustStatus(t, resp, body, http.StatusBadRequest)
	}
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/account/"+a.ID+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	all := decodeBody[[]store.Device](t, body)
	if len(all) != 3 || all[0].ID != a.DeviceID || all[1].ID != phone.ID {
		t.Errorf("device list after creates = %+v", all)
	}

	// Rename and change icon without touching policy or rules_version.
	resp, body = doJSON(t, a.hc, http.MethodPatch, e.srv.URL+"/api/account/"+a.ID+"/device/"+phone.ID, map[string]string{"name": "  Work Phone  ", "icon": "laptop"}, nil)
	mustStatus(t, resp, body, http.StatusOK)
	patched := decodeBody[store.Device](t, body)
	if patched.Name != "Work Phone" || patched.Icon != "laptop" || patched.RulesVersion != phone.RulesVersion || strings.Join(patched.Lists, ",") != "oisd-big,hagezi-tif" {
		t.Errorf("patched device = %+v", patched)
	}
	resp, body = doJSON(t, a.hc, http.MethodPatch, e.srv.URL+"/api/account/"+a.ID+"/device/"+phone.ID, map[string]string{"icon": "tablet"}, nil)
	mustStatus(t, resp, body, http.StatusOK)
	if p2 := decodeBody[store.Device](t, body); p2.Name != "Work Phone" || p2.Icon != "tablet" {
		t.Errorf("partial patch = %+v", p2)
	}
	resp, body = doJSON(t, a.hc, http.MethodPatch, e.srv.URL+"/api/account/"+a.ID+"/device/"+phone.ID, map[string]string{"icon": "toaster"}, nil)
	mustStatus(t, resp, body, http.StatusBadRequest)
	resp, body = doJSON(t, a.hc, http.MethodPatch, e.srv.URL+"/api/account/"+a.ID+"/device/doesnotexist", map[string]string{"name": "X"}, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	resp, body = doJSON(t, a.hc, http.MethodPatch, e.srv.URL+"/api/account/"+a.ID+"/device/"+phone.ID, map[string]string{"name": ""}, nil)
	mustStatus(t, resp, body, http.StatusBadRequest)

	// The open-source client authenticates rules endpoints with Bearer <key>.
	bearer := map[string]string{"Authorization": "Bearer " + a.Key}
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+a.DeviceID+"/rules/version", nil, bearer)
	mustStatus(t, resp, body, http.StatusOK)
	rv := decodeBody[struct {
		ProfileID      string `json:"profile_id"`
		AccountID      string `json:"account_id"`
		RulesVersion   int64  `json:"rules_version"`
		RulesUpdatedAt int64  `json:"rules_updated_at"`
	}](t, body)
	if rv.ProfileID != a.DeviceID || rv.AccountID != a.ID || rv.RulesVersion != 1 || rv.RulesUpdatedAt != d.RulesUpdatedAt {
		t.Errorf("rules version = %+v", rv)
	}
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+a.DeviceID+"/rules/version", nil, map[string]string{"Authorization": "Token " + a.Key})
	mustStatus(t, resp, body, http.StatusUnauthorized)
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+a.DeviceID+"/rules/version", nil, map[string]string{"Authorization": "Bearer abandon-ability-able-about"})
	mustStatus(t, resp, body, http.StatusUnauthorized)
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+a.DeviceID, nil, bearer)
	mustStatus(t, resp, body, http.StatusOK)
	if prof := decodeBody[store.Device](t, body); prof.ID != a.DeviceID || prof.CustomRules != "" {
		t.Errorf("profile via bearer = %+v", prof)
	}
	resp, body = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+a.DeviceID, nil, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)
}

func TestRedactedAPIPath(t *testing.T) {
	cases := map[string]string{
		"/api/account/a1/domain/ads.example.com/stats":         "/api/account/a1/domain/{domain}/stats",
		"/api/account/a1/device/p1/domain/ads.example.com/map": "/api/account/a1/device/p1/domain/{domain}/map",
		"/api/profile/p1/domain/ads.example.com/stats":         "/api/profile/p1/domain/{domain}/stats",
		"/api/account/a1/domain":                               "/api/account/a1/domain",
		"/api/account/a1/stats":                                "/api/account/a1/stats",
	}
	for in, want := range cases {
		if got := redactedAPIPath(in); got != want {
			t.Errorf("redactedAPIPath(%q) = %q, want %q", in, got, want)
		}
	}
}

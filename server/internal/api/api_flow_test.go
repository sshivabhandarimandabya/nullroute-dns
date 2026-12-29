package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"nullroutedns/server/internal/store"
)

type rulesEvent struct {
	ProfileID          string `json:"profile_id"`
	AccountID          string `json:"account_id"`
	RulesVersion       int64  `json:"rules_version"`
	RulesUpdatedAt     int64  `json:"rules_updated_at"`
	ListsChanged       bool   `json:"lists_changed"`
	CustomRulesChanged bool   `json:"custom_rules_changed"`
}

func rulesVersionMatch(want int64) func(string) bool {
	return func(s string) bool {
		var ev rulesEvent
		return json.Unmarshal([]byte(s), &ev) == nil && ev.RulesVersion == want
	}
}

func TestProfileConfigRulesAndDoH(t *testing.T) {
	e := newTestAPI(t)
	a := e.createAccount(t)
	pid := a.DeviceID
	bearer := map[string]string{"Authorization": "Bearer " + a.Key}
	deviceURL := e.srv.URL + "/api/account/" + a.ID + "/device/" + pid

	// Rules SSE via Bearer (the open-source client's auth style).
	stream := openSSE(t, &http.Client{}, e.srv.URL+"/api/profile/"+pid+"/rules/stream", bearer)
	stream.expectLine(t, 2*time.Second, ": connected")
	var cur rulesEvent
	initial := stream.nextData(t, 2*time.Second, func(s string) bool {
		return json.Unmarshal([]byte(s), &cur) == nil
	})
	if cur.ProfileID != pid || cur.AccountID != a.ID || cur.RulesVersion != 1 || cur.RulesUpdatedAt <= 0 || cur.ListsChanged || cur.CustomRulesChanged {
		t.Fatalf("initial rules event = %s", initial)
	}

	// Full configuration update, written the way the dashboard does it.
	full := map[string]any{
		"lists":          []string{"oisd-big", "hagezi-tif", "hagezi-pro"},
		"custom_rules":   "# my rules\n@@||ad.doubleclick.net^\n||allowed.example^\n*.Wild.Example\n",
		"dns_provider":   "privacy",
		"preset_id":      "custom",
		"policy_modules": map[string]bool{"adult-content": false, "gambling": true, "social-apps": false},
	}
	resp, body := doJSON(t, a.hc, http.MethodPut, deviceURL, full, nil)
	mustStatus(t, resp, body, http.StatusOK)
	upd := decodeBody[store.Device](t, body)
	wantRules := "@@||ad.doubleclick.net^\n||allowed.example^\n||wild.example^"
	if upd.RulesVersion <= 1 || upd.RulesUpdatedAt <= 0 {
		t.Errorf("rules version not bumped: %+v", upd)
	}
	v2 := upd.RulesVersion
	if upd.CustomRules != wantRules {
		t.Errorf("custom rules = %q, want %q", upd.CustomRules, wantRules)
	}
	if strings.Join(upd.Lists, ",") != "oisd-big,hagezi-tif,hagezi-pro" || upd.DNSProvider != "privacy" || upd.PresetID != "custom" {
		t.Errorf("saved config = %+v", upd)
	}
	if !upd.PolicyModules["gambling"] || upd.PolicyModules["adult-content"] || upd.PolicyModules["social-apps"] {
		t.Errorf("saved modules = %+v", upd.PolicyModules)
	}
	if upd.ID != pid || upd.Name != "My Device" || upd.Icon != "desktop" || upd.CreatedAt <= 0 || upd.AccountID != a.ID {
		t.Errorf("config update changed identity fields: %+v", upd)
	}

	// The SSE stream announces the new rules version to connected clients.
	raw := stream.nextData(t, 4*time.Second, rulesVersionMatch(v2))
	ev := decodeBody[rulesEvent](t, []byte(raw))
	if ev.ProfileID != pid || ev.AccountID != a.ID || ev.RulesVersion != v2 || ev.RulesUpdatedAt != upd.RulesUpdatedAt || !ev.ListsChanged || !ev.CustomRulesChanged {
		t.Errorf("rules event = %+v", ev)
	}
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/rules/version", nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	rv := decodeBody[struct {
		ProfileID      string `json:"profile_id"`
		AccountID      string `json:"account_id"`
		RulesVersion   int64  `json:"rules_version"`
		RulesUpdatedAt int64  `json:"rules_updated_at"`
	}](t, body)
	if rv.RulesVersion != v2 || rv.RulesUpdatedAt != upd.RulesUpdatedAt || rv.ProfileID != pid || rv.AccountID != a.ID {
		t.Errorf("rules/version = %+v", rv)
	}

	// DoH now enforces the saved policy.
	checkA := func(name, want string) {
		t.Helper()
		resp, msg := doDoH(t, e.srv.URL, "/dns-query/"+pid, "", name, dns.TypeA)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("DoH %s: status %d", name, resp.StatusCode)
		}
		if got := answerA(msg); got != want {
			t.Errorf("DoH %s A = %q, want %q", name, got, want)
		}
	}
	checkA("ad.doubleclick.net", "93.184.216.34") // custom allow overrides OISD Big
	checkA("sub.ad.doubleclick.net", "93.184.216.34")
	checkA("allowed.example", "0.0.0.0") // custom block
	checkA("x.allowed.example", "0.0.0.0")
	checkA("wild.example", "0.0.0.0")
	checkA("gambling.example", "0.0.0.0") // gambling module enabled
	checkA("sub.gambling.example", "0.0.0.0")
	checkA("adult.example", "93.184.216.34") // adult module disabled
	checkA("pro.example", "0.0.0.0")         // explicit hagezi-pro selection
	checkA("malware.example", "0.0.0.0")     // default threat list
	checkA("example.org", "93.184.216.34")

	// Other record types on blocked names: AAAA -> ::, HTTPS -> NODATA.
	resp, msg := doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "allowed.example", dns.TypeAAAA)
	if resp.StatusCode != http.StatusOK || answerAAAA(msg) != "::" {
		t.Errorf("blocked AAAA = %q (status %d, answers %v)", answerAAAA(msg), resp.StatusCode, msg.Answer)
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "allowed.example", dns.TypeHTTPS)
	if resp.StatusCode != http.StatusOK || msg.Rcode != dns.RcodeSuccess || len(msg.Answer) != 0 {
		t.Errorf("blocked HTTPS = rcode %d answers %v", msg.Rcode, msg.Answer)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Content-Security-Policy") != "" {
		t.Errorf("DoH headers = %v", resp.Header)
	}

	// DoH over GET (RFC 8484 ?dns= base64url).
	q := new(dns.Msg)
	q.SetQuestion("example.org.", dns.TypeA)
	wire, _ := q.Pack()
	resp, body = doReq(t, http.DefaultClient, http.MethodGet, e.srv.URL+"/dns-query/"+pid+"?dns="+base64.RawURLEncoding.EncodeToString(wire), nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	getMsg := new(dns.Msg)
	if err := getMsg.Unpack(body); err != nil {
		t.Fatalf("unpack DoH GET answer: %v", err)
	}
	if got := answerA(getMsg); got != "93.184.216.34" {
		t.Errorf("DoH GET answer = %q", got)
	}

	// Dedicated DoH hostname: https://dns.test/<profile>.
	resp, msg = doDoH(t, e.srv.URL, "/"+pid, "dns.test", "ad.doubleclick.net", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "93.184.216.34" {
		t.Errorf("DoH host allowed answer = %q (status %d)", answerA(msg), resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/"+pid, "DNS.TEST:443", "allowed.example", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "0.0.0.0" {
		t.Errorf("DoH host blocked answer = %q (status %d)", answerA(msg), resp.StatusCode)
	}
	// The dedicated DoH host also accepts the /dns-query/<profile> form so a
	// DOH_BASE_URL such as https://dns.test/dns-query works for every client.
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+pid, "dns.test", "allowed.example", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "0.0.0.0" {
		t.Errorf("DoH host /dns-query blocked answer = %q (status %d)", answerA(msg), resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+pid, "dns.test", "ad.doubleclick.net", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "93.184.216.34" {
		t.Errorf("DoH host /dns-query allowed answer = %q (status %d)", answerA(msg), resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/dns-query/"+pid, "dns.test", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("DoH host nested path status = %d", resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/nope", "dns.test", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("DoH host unknown profile status = %d", resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/nope", "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("main-host unknown profile status = %d", resp.StatusCode)
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/bad%20id", "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid profile status = %d", resp.StatusCode)
	}
	resp, body = doReq(t, http.DefaultClient, http.MethodGet, e.srv.URL+"/", nil, map[string]string{"Host": "dns.test"})
	mustStatus(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), "DNS-over-HTTPS endpoint") {
		t.Errorf("DoH host root body = %q", body)
	}
	resp, body = doReq(t, http.DefaultClient, http.MethodGet, e.srv.URL+"/x/y", nil, map[string]string{"Host": "dns.test"})
	mustStatus(t, resp, body, http.StatusNotFound)

	// Invalid updates are rejected without changing the saved config.
	var many strings.Builder
	for i := 0; i < 1001; i++ {
		fmt.Fprintf(&many, "||r%d.example^\n", i)
	}
	badConfigs := []struct {
		name    string
		patch   map[string]any
		wantSub string
	}{
		{"unknown list", map[string]any{"lists": []string{"oisd-big", "nope"}}, "Unknown filter list: nope"},
		{"bad preset", map[string]any{"preset_id": "max"}, "Unknown protection preset"},
		{"bad provider", map[string]any{"dns_provider": "bogus"}, "Unknown DNS provider"},
		{"unknown module", map[string]any{"policy_modules": map[string]bool{"evil": true}}, "Unknown policy module: evil"},
		{"bad rule", map[string]any{"custom_rules": "||bad rule^"}, "rule on line 1"},
		{"too many rules", map[string]any{"custom_rules": many.String()}, "too many custom rules"},
	}
	for _, tc := range badConfigs {
		resp, body = doJSON(t, a.hc, http.MethodPut, deviceURL, tc.patch, nil)
		mustStatus(t, resp, body, http.StatusBadRequest)
		if m := decodeBody[map[string]string](t, body); !strings.Contains(m["error"], tc.wantSub) {
			t.Errorf("%s: error = %q, want substring %q", tc.name, m["error"], tc.wantSub)
		}
	}
	resp, body = doReq(t, a.hc, http.MethodPut, deviceURL, []byte(`{"lists":[]}`), map[string]string{"Content-Type": "text/plain"})
	mustStatus(t, resp, body, http.StatusBadRequest)
	if m := decodeBody[map[string]string](t, body); !strings.Contains(m["error"], "Content-Type must be application/json") {
		t.Errorf("content-type error = %v", m)
	}
	resp, body = doReq(t, a.hc, http.MethodPut, deviceURL, []byte("{nope"), map[string]string{"Content-Type": "application/json"})
	mustStatus(t, resp, body, http.StatusBadRequest)
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/profile/"+pid, nil, nil)
	mustStatus(t, resp, body, http.StatusOK)
	unchanged := decodeBody[store.Device](t, body)
	if unchanged.RulesVersion != v2 || unchanged.CustomRules != wantRules || len(unchanged.Lists) != 3 || unchanged.DNSProvider != "privacy" || !unchanged.PolicyModules["gambling"] {
		t.Errorf("invalid updates changed config: %+v", unchanged)
	}

	// Partial update: only custom_rules; everything else is preserved.
	resp, body = doJSON(t, a.hc, http.MethodPut, deviceURL, map[string]any{"custom_rules": ""}, nil)
	mustStatus(t, resp, body, http.StatusOK)
	part := decodeBody[store.Device](t, body)
	v3 := part.RulesVersion
	if v3 <= v2 || part.CustomRules != "" || len(part.Lists) != 3 || part.PresetID != "custom" || part.DNSProvider != "privacy" || !part.PolicyModules["gambling"] {
		t.Errorf("partial update = %+v", part)
	}
	raw = stream.nextData(t, 4*time.Second, rulesVersionMatch(v3))
	ev = decodeBody[rulesEvent](t, []byte(raw))
	if ev.RulesVersion != v3 || ev.ListsChanged || !ev.CustomRulesChanged {
		t.Errorf("partial rules event = %+v", ev)
	}
	checkA("ad.doubleclick.net", "0.0.0.0") // allow rule removed -> OISD Big blocks again
	checkA("gambling.example", "0.0.0.0")

	// Partial update: only policy_modules; lists_changed is true because the
	// enabled module set changes the effective list set.
	resp, body = doJSON(t, a.hc, http.MethodPut, deviceURL, map[string]any{"policy_modules": map[string]bool{"gambling": false}}, nil)
	mustStatus(t, resp, body, http.StatusOK)
	part2 := decodeBody[store.Device](t, body)
	v4 := part2.RulesVersion
	if v4 <= v3 || len(part2.Lists) != 3 || part2.DNSProvider != "privacy" || part2.PolicyModules["gambling"] || len(part2.PolicyModules) != 3 {
		t.Errorf("module partial update = %+v", part2)
	}
	raw = stream.nextData(t, 4*time.Second, rulesVersionMatch(v4))
	ev = decodeBody[rulesEvent](t, []byte(raw))
	if ev.RulesVersion != v4 || !ev.ListsChanged || ev.CustomRulesChanged {
		t.Errorf("module rules event = %+v", ev)
	}
	checkA("gambling.example", "93.184.216.34") // module disabled again
	checkA("malware.example", "0.0.0.0")

	// Legacy profile PUT with Bearer key (client-compatible write path).
	resp, body = doJSON(t, newSessionClient(t), http.MethodPut, e.srv.URL+"/api/profile/"+pid, map[string]any{"dns_provider": "security"}, bearer)
	mustStatus(t, resp, body, http.StatusOK)
	legacy := decodeBody[store.Device](t, body)
	if legacy.DNSProvider != "security" || legacy.RulesVersion <= v4 || len(legacy.Lists) != 3 {
		t.Errorf("legacy profile PUT = %+v", legacy)
	}
	resp, body = doJSON(t, newSessionClient(t), http.MethodPut, e.srv.URL+"/api/profile/"+pid, map[string]any{"dns_provider": "automatic"}, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)
}

func TestQueriesStatsAndStreams(t *testing.T) {
	e := newTestAPI(t)
	a := e.createAccount(t)
	pid := a.DeviceID
	base := e.srv.URL + "/api/account/" + a.ID
	devBase := base + "/device/" + pid
	bearer := map[string]string{"Authorization": "Bearer " + a.Key}

	// Seed two queries: one blocked, one allowed.
	resp, msg := doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "ad.doubleclick.net", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "0.0.0.0" {
		t.Fatalf("blocked query failed: status %d answer %q", resp.StatusCode, answerA(msg))
	}
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "93.184.216.34" {
		t.Fatalf("allowed query failed: status %d answer %q", resp.StatusCode, answerA(msg))
	}

	type pageResp struct {
		Entries    []store.QueryEntry `json:"entries"`
		NextCursor string             `json:"next_cursor"`
	}
	var page pageResp
	waitUntil(t, "two query logs", func() bool {
		r, b := doReq(t, a.hc, http.MethodGet, devBase+"/queries?limit=10", nil, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("queries status %d: %s", r.StatusCode, b)
		}
		page = decodeBody[pageResp](t, b)
		return len(page.Entries) == 2
	})
	if page.NextCursor != "" {
		t.Errorf("next_cursor = %q, want empty", page.NextCursor)
	}
	newest, oldest := page.Entries[0], page.Entries[1]
	if newest.Domain != "example.org" || newest.Action != "allowed" || newest.MatchedList != "" {
		t.Errorf("newest entry = %+v", newest)
	}
	if oldest.Domain != "ad.doubleclick.net" || oldest.Action != "blocked" || oldest.MatchedList != "OISD Big" {
		t.Errorf("oldest entry = %+v", oldest)
	}
	if newest.ID <= oldest.ID || newest.EventID == "" || newest.EventID != "db-"+strconv.FormatInt(newest.ID, 10) {
		t.Errorf("entry ids = %+v / %+v", newest, oldest)
	}
	for _, en := range page.Entries {
		if en.ProfileID != pid || en.DeviceID != pid || en.QueryType != "A" || en.RCode != 0 || en.LatencyMs < 0 || en.Timestamp <= 0 || en.TsNs <= 0 {
			t.Errorf("entry fields = %+v", en)
		}
	}

	// Pagination: limit 1 with cursor.
	r, b := doReq(t, a.hc, http.MethodGet, devBase+"/queries?limit=1", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	p1 := decodeBody[pageResp](t, b)
	if len(p1.Entries) != 1 || p1.Entries[0].ID != newest.ID || p1.NextCursor == "" {
		t.Fatalf("first page = %+v", p1)
	}
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/queries?limit=1&cursor="+p1.NextCursor, nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	p2 := decodeBody[pageResp](t, b)
	if len(p2.Entries) != 1 || p2.Entries[0].ID != oldest.ID || p2.NextCursor != "" {
		t.Fatalf("second page = %+v", p2)
	}

	// Search and action filters.
	for _, tc := range []struct {
		query string
		want  int
		first string
	}{
		{"search=DOUBLECLICK", 1, "ad.doubleclick.net"},
		{"action=blocked", 1, "ad.doubleclick.net"},
		{"action=allowed", 1, "example.org"},
		{"search=nomatch", 0, ""},
		{"window=1h", 2, "example.org"},
	} {
		r, b = doReq(t, a.hc, http.MethodGet, devBase+"/queries?"+tc.query, nil, nil)
		mustStatus(t, r, b, http.StatusOK)
		pg := decodeBody[pageResp](t, b)
		if len(pg.Entries) != tc.want || (tc.want > 0 && pg.Entries[0].Domain != tc.first) {
			t.Errorf("queries?%s = %d entries (first %v)", tc.query, len(pg.Entries), pg.Entries)
		}
		if tc.want == 0 && (pg.Entries == nil || len(pg.Entries) != 0) {
			t.Errorf("empty result must be [] not null: %s", b)
		}
	}
	for _, qs := range []string{"limit=0", "limit=500", "cursor=abc", "since=abc"} {
		r, b = doReq(t, a.hc, http.MethodGet, devBase+"/queries?"+qs, nil, nil)
		mustStatus(t, r, b, http.StatusBadRequest)
	}
	// Account-wide view aggregates every device.
	r, b = doReq(t, a.hc, http.MethodGet, base+"/queries?limit=10", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if all := decodeBody[pageResp](t, b); len(all.Entries) != 2 {
		t.Errorf("account-wide entries = %d", len(all.Entries))
	}

	// Stats: device scope.
	type statsResp struct {
		Window          string            `json:"window"`
		WindowHours     int               `json:"window_hours"`
		TotalQueries    int64             `json:"total_queries"`
		BlockedCount    int64             `json:"blocked_count"`
		AllowedCount    int64             `json:"allowed_count"`
		BlockRate       float64           `json:"block_rate"`
		BlockSources    map[string]int    `json:"block_sources"`
		QueryTypes      map[string]int    `json:"query_types"`
		QueriesOverTime []store.Bucket    `json:"queries_over_time"`
		TopBlocked      []store.TopDomain `json:"top_blocked"`
		TopAllowed      []store.TopDomain `json:"top_allowed"`
	}
	checkStats := func(url string, wantTotal, wantBlocked int64, wantRate float64) statsResp {
		t.Helper()
		r, b := doReq(t, a.hc, http.MethodGet, url, nil, nil)
		mustStatus(t, r, b, http.StatusOK)
		st := decodeBody[statsResp](t, b)
		if st.Window != "24h" || st.WindowHours != 24 || st.TotalQueries != wantTotal || st.BlockedCount != wantBlocked || st.AllowedCount != wantTotal-wantBlocked {
			t.Errorf("stats at %s = %+v", url, st)
		}
		if st.BlockRate != wantRate {
			t.Errorf("block_rate = %v, want %v", st.BlockRate, wantRate)
		}
		if len(st.QueriesOverTime) != 24 {
			t.Errorf("queries_over_time len = %d", len(st.QueriesOverTime))
		}
		var total, blocked int64
		for _, bk := range st.QueriesOverTime {
			total += bk.Total
			blocked += bk.Blocked
		}
		if total != wantTotal || blocked != wantBlocked {
			t.Errorf("bucket sums = %d/%d, want %d/%d", total, blocked, wantTotal, wantBlocked)
		}
		return st
	}
	st := checkStats(devBase+"/stats?window=24h", 2, 1, 50)
	if st.BlockSources["OISD Big"] != 1 || st.QueryTypes["A"] != 2 {
		t.Errorf("stats maps = %v / %v", st.BlockSources, st.QueryTypes)
	}
	if len(st.TopBlocked) != 1 || st.TopBlocked[0].Domain != "ad.doubleclick.net" || st.TopBlocked[0].Count != 1 || len(st.TopBlocked[0].Hourly) != 24 {
		t.Errorf("top_blocked = %+v", st.TopBlocked)
	}
	if len(st.TopAllowed) != 1 || st.TopAllowed[0].Domain != "example.org" || st.TopAllowed[0].Count != 1 || len(st.TopAllowed[0].Hourly) != 24 {
		t.Errorf("top_allowed = %+v", st.TopAllowed)
	}
	checkStats(base+"/stats", 2, 1, 50)
	// Window clamping: requested 999h becomes 24h.
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/stats?window=999h", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if clamped := decodeBody[statsResp](t, b); clamped.Window != "24h" || clamped.WindowHours != 24 {
		t.Errorf("clamped window = %s/%d", clamped.Window, clamped.WindowHours)
	}
	// Bearer access to the legacy profile stats endpoint.
	r, b = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/stats", nil, bearer)
	mustStatus(t, r, b, http.StatusOK)
	if bs := decodeBody[statsResp](t, b); bs.TotalQueries != 2 || bs.BlockedCount != 1 {
		t.Errorf("bearer stats = %+v", bs)
	}

	// DNS map (mindmap).
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/mindmap", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	mm := decodeBody[struct {
		WindowHours int `json:"window_hours"`
		Domains     []struct {
			Domain       string `json:"domain"`
			Count        int64  `json:"count"`
			BlockedCount int64  `json:"blocked_count"`
			Action       string `json:"action"`
		} `json:"domains"`
		GeneratedAt int64 `json:"generated_at"`
	}](t, b)
	if mm.WindowHours != 24 || len(mm.Domains) != 2 || mm.GeneratedAt <= 0 {
		t.Fatalf("mindmap = %+v", mm)
	}
	if mm.Domains[0].Domain != "ad.doubleclick.net" || mm.Domains[0].Action != "blocked" || mm.Domains[0].BlockedCount != 1 || mm.Domains[0].Count != 1 {
		t.Errorf("mindmap[0] = %+v", mm.Domains[0])
	}
	if mm.Domains[1].Domain != "example.org" || mm.Domains[1].Action != "allowed" || mm.Domains[1].BlockedCount != 0 {
		t.Errorf("mindmap[1] = %+v", mm.Domains[1])
	}

	// Per-domain stats.
	type domainStats struct {
		Domain       string              `json:"domain"`
		WindowHours  int                 `json:"window_hours"`
		TotalQueries int64               `json:"total_queries"`
		BlockedCount int64               `json:"blocked_count"`
		AllowedCount int64               `json:"allowed_count"`
		BlockRate    float64             `json:"block_rate"`
		Action       string              `json:"action"`
		QueryTypes   map[string]int      `json:"query_types"`
		Sources      map[string]int      `json:"sources"`
		LatencyAvgMs float64             `json:"latency_avg_ms"`
		FirstSeen    int64               `json:"first_seen"`
		LastSeen     int64               `json:"last_seen"`
		Devices      []store.DeviceCount `json:"devices"`
	}
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/domain/ad.doubleclick.net/stats", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	ds := decodeBody[domainStats](t, b)
	if ds.Domain != "ad.doubleclick.net" || ds.WindowHours != 24 || ds.TotalQueries != 1 || ds.BlockedCount != 1 || ds.AllowedCount != 0 || ds.BlockRate != 100 || ds.Action != "blocked" {
		t.Errorf("domain stats = %+v", ds)
	}
	if ds.Sources["OISD Big"] != 1 || ds.QueryTypes["A"] != 1 || len(ds.Devices) != 1 || ds.Devices[0].DeviceID != pid || ds.Devices[0].Count != 1 {
		t.Errorf("domain stats detail = %+v", ds)
	}
	if ds.FirstSeen <= 0 || ds.LastSeen < ds.FirstSeen || ds.LatencyAvgMs < 0 {
		t.Errorf("domain stats timing = %+v", ds)
	}
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/domain/unknown.example/stats", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	none := decodeBody[domainStats](t, b)
	if none.Action != "none" || none.TotalQueries != 0 || none.Devices == nil || len(none.Devices) != 0 {
		t.Errorf("unknown domain stats = %+v", none)
	}
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/domain/bad%20domain/stats", nil, nil)
	mustStatus(t, r, b, http.StatusBadRequest)
	r, b = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/domain/example.org/map", nil, bearer)
	mustStatus(t, r, b, http.StatusOK)
	r, b = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/domain/ad.doubleclick.net/stats", nil, bearer)
	mustStatus(t, r, b, http.StatusOK)
	if alias := decodeBody[domainStats](t, b); alias.TotalQueries != 1 || alias.Action != "blocked" {
		t.Errorf("profile domain alias = %+v", alias)
	}

	// Live query stream (device scope, cookie auth).
	sseClient := &http.Client{Jar: a.hc.Jar}
	stream := openSSE(t, sseClient, devBase+"/stream", nil)
	stream.expectLine(t, 2*time.Second, ": connected")
	doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "live.example", dns.TypeA)
	payload := stream.nextData(t, 4*time.Second, func(s string) bool {
		var q store.QueryEntry
		return json.Unmarshal([]byte(s), &q) == nil && q.Domain == "live.example"
	})
	var live store.QueryEntry
	if err := json.Unmarshal([]byte(payload), &live); err != nil {
		t.Fatalf("live payload: %v", err)
	}
	if live.Action != "allowed" || live.ProfileID != pid || live.DeviceID != pid || live.QueryType != "A" || live.MatchedList != "" || live.Timestamp <= 0 || live.TsNs <= 0 {
		t.Errorf("live event = %+v", live)
	}
	if live.ID <= 0 || live.EventID != "db-"+strconv.FormatInt(live.ID, 10) {
		t.Errorf("live event id = %+v", live)
	}
	// Account-wide stream sees events from every device of the account.
	streamAll := openSSE(t, sseClient, base+"/stream", nil)
	streamAll.expectLine(t, 2*time.Second, ": connected")
	doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "account-stream.example", dns.TypeA)
	payload = streamAll.nextData(t, 4*time.Second, func(s string) bool {
		var q store.QueryEntry
		return json.Unmarshal([]byte(s), &q) == nil && q.Domain == "account-stream.example"
	})
	var acctEv store.QueryEntry
	_ = json.Unmarshal([]byte(payload), &acctEv)
	if acctEv.ProfileID != pid || acctEv.Action != "allowed" {
		t.Errorf("account stream event = %+v", acctEv)
	}
	// Streams require auth.
	r, b = doReq(t, newSessionClient(t), http.MethodGet, base+"/stream", nil, nil)
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/stream", nil, nil)
	mustStatus(t, r, b, http.StatusUnauthorized)

	// Apple configuration profile.
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/apple-profile", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if ct := r.Header.Get("Content-Type"); ct != "application/x-apple-aspen-config; charset=utf-8" {
		t.Errorf("apple profile content-type = %q", ct)
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="nullroute-`+pid+`.mobileconfig"`) {
		t.Errorf("apple profile content-disposition = %q", cd)
	}
	plist := string(b)
	for _, want := range []string{
		"<string>https://dns.test/" + pid + "</string>", "<key>DNSProtocol</key>", "<string>HTTPS</string>",
		"com.apple.dnsSettings.managed", "com.nullroute.dns.settings." + pid, "com.nullroute.dns.profile." + pid, "<key>PayloadType</key>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("apple profile missing %q", want)
		}
	}
	if strings.Count(plist, "<key>PayloadUUID</key>") != 2 || !strings.HasPrefix(plist, "<?xml") || !strings.Contains(plist, "</plist>") {
		t.Errorf("apple profile structure invalid")
	}
	r, b = doReq(t, newSessionClient(t), http.MethodGet, devBase+"/apple-profile", nil, nil)
	mustStatus(t, r, b, http.StatusUnauthorized)

	// Per-device history deletion.
	r, b = doReq(t, a.hc, http.MethodDelete, devBase+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	del := decodeBody[map[string]float64](t, b)
	if del["deleted_queries"] < 4 {
		t.Errorf("deleted_queries = %v, want >= 4", del["deleted_queries"])
	}
	empty := checkStats(devBase+"/stats", 0, 0, 0)
	if len(empty.TopBlocked) != 0 || len(empty.TopAllowed) != 0 {
		t.Errorf("top lists after delete = %+v / %+v", empty.TopBlocked, empty.TopAllowed)
	}
	r, b = doReq(t, a.hc, http.MethodGet, devBase+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if after := decodeBody[pageResp](t, b); after.Entries == nil || len(after.Entries) != 0 {
		t.Errorf("queries after delete = %s", b)
	}
	// Daily aggregate proof survives history deletion.
	r, b = doReq(t, newSessionClient(t), http.MethodGet, e.srv.URL+"/api/public/proof", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if pr := decodeBody[map[string]any](t, b); pr["blocked_queries"].(float64) < 1 {
		t.Errorf("proof after delete = %v", pr)
	}

	// Delete via account endpoint with ?device=.
	doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "ad.doubleclick.net", dns.TypeA)
	waitUntil(t, "new log after delete", func() bool {
		rr, bb := doReq(t, a.hc, http.MethodGet, devBase+"/queries", nil, nil)
		return rr.StatusCode == http.StatusOK && len(decodeBody[pageResp](t, bb).Entries) == 1
	})
	r, b = doReq(t, a.hc, http.MethodDelete, base+"/queries?device="+pid, nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if m := decodeBody[map[string]float64](t, b); m["deleted_queries"] < 1 {
		t.Errorf("delete?device deleted = %v", m)
	}
	checkStats(devBase+"/stats", 0, 0, 0)
	// Unknown device query parameter is rejected.
	r, b = doReq(t, a.hc, http.MethodDelete, base+"/queries?device=nope", nil, nil)
	mustStatus(t, r, b, http.StatusNotFound)
	// Delete the whole account history.
	doDoH(t, e.srv.URL, "/dns-query/"+pid, "", "example.org", dns.TypeA)
	waitUntil(t, "new log before account delete", func() bool {
		rr, bb := doReq(t, a.hc, http.MethodGet, base+"/queries", nil, nil)
		return rr.StatusCode == http.StatusOK && len(decodeBody[pageResp](t, bb).Entries) == 1
	})
	r, b = doReq(t, a.hc, http.MethodDelete, base+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if m := decodeBody[map[string]float64](t, b); m["deleted_queries"] < 1 {
		t.Errorf("account delete queries = %v", m)
	}
	checkStats(base+"/stats", 0, 0, 0)

	// Cross-account access attempts.
	b2 := e.createAccount(t)
	r, b = doReq(t, b2.hc, http.MethodGet, devBase+"/stats", nil, nil)
	mustStatus(t, r, b, http.StatusForbidden)
	r, b = doReq(t, b2.hc, http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/stats", nil, nil)
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, b2.hc, http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/stats", nil, map[string]string{"Authorization": "Bearer " + b2.Key})
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, b2.hc, http.MethodGet, e.srv.URL+"/api/profile/"+pid+"/rules/version", nil, map[string]string{"Authorization": "Bearer " + b2.Key})
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, a.hc, http.MethodGet, base+"/device/"+b2.DeviceID+"/stats", nil, nil)
	mustStatus(t, r, b, http.StatusNotFound)
	r, b = doReq(t, b2.hc, http.MethodDelete, base+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusForbidden)
	r, b = doReq(t, b2.hc, http.MethodDelete, devBase+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusForbidden)
	r, b = doReq(t, newSessionClient(t), http.MethodDelete, e.srv.URL+"/api/profile/"+pid+"/queries", nil, nil)
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, newSessionClient(t), http.MethodDelete, e.srv.URL+"/api/profile/"+pid+"/queries", nil, bearer)
	mustStatus(t, r, b, http.StatusOK)
	// B's own stats work and are empty.
	anon := newSessionClient(t)
	r, b = doReq(t, anon, http.MethodGet, e.srv.URL+"/api/account/"+b2.ID+"/stats", nil, map[string]string{"Authorization": "Bearer " + b2.Key})
	mustStatus(t, r, b, http.StatusUnauthorized)
	r, b = doReq(t, b2.hc, http.MethodGet, e.srv.URL+"/api/account/"+b2.ID+"/stats", nil, nil)
	mustStatus(t, r, b, http.StatusOK)
	if bs := decodeBody[statsResp](t, b); bs.TotalQueries != 0 {
		t.Errorf("B stats = %+v", bs)
	}

	// CSRF: state-changing API calls reject foreign origins but accept same-origin.
	fresh := newSessionClient(t)
	r, b = doJSON(t, fresh, http.MethodPost, e.srv.URL+"/api/account", nil, map[string]string{"Origin": "https://evil.example"})
	mustStatus(t, r, b, http.StatusForbidden)
	if m := decodeBody[map[string]string](t, b); m["error"] != "Cross-origin request rejected" {
		t.Errorf("csrf error = %v", m)
	}
	r, b = doJSON(t, fresh, http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": a.Key}, map[string]string{"Origin": "null"})
	mustStatus(t, r, b, http.StatusForbidden)
	r, b = doJSON(t, fresh, http.MethodPost, e.srv.URL+"/api/account", nil, map[string]string{"Origin": e.srv.URL})
	mustStatus(t, r, b, http.StatusCreated)
	// The configured PUBLIC_URL origin is trusted even when a proxy rewrites
	// the Host header (PUBLIC_URL is http://example.test in this test).
	r, b = doJSON(t, fresh, http.MethodPost, e.srv.URL+"/api/account", nil, map[string]string{"Origin": "http://example.test"})
	mustStatus(t, r, b, http.StatusCreated)
	r, b = doJSON(t, fresh, http.MethodPost, e.srv.URL+"/api/account", nil, map[string]string{"Origin": "https://example.test"})
	mustStatus(t, r, b, http.StatusForbidden)
}

func TestDeviceAndAccountCleanup(t *testing.T) {
	e := newTestAPI(t)
	a := e.createAccount(t)
	base := e.srv.URL + "/api/account/" + a.ID

	resp, body := doJSON(t, a.hc, http.MethodPost, base+"/devices", map[string]string{"name": "Second", "icon": "laptop"}, nil)
	mustStatus(t, resp, body, http.StatusCreated)
	d2 := decodeBody[store.Device](t, body)

	// New devices get Standard defaults and block right away.
	resp, msg := doDoH(t, e.srv.URL, "/dns-query/"+d2.ID, "", "malware.example", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "0.0.0.0" {
		t.Fatalf("new device DoH = %d %q", resp.StatusCode, answerA(msg))
	}
	// Prime the engine cache, then delete the device.
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+d2.ID, "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "93.184.216.34" {
		t.Fatalf("new device allowed DoH = %d %q", resp.StatusCode, answerA(msg))
	}

	resp, body = doReq(t, a.hc, http.MethodDelete, base+"/device/"+d2.ID, nil, nil)
	mustStatus(t, resp, body, http.StatusNoContent)
	resp, body = doReq(t, a.hc, http.MethodDelete, base+"/device/"+d2.ID, nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	if m := decodeBody[map[string]string](t, body); m["error"] != "Device not found" {
		t.Errorf("delete missing device = %v", m)
	}
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/profile/"+d2.ID, nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+d2.ID, "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted profile DoH status = %d", resp.StatusCode)
	}
	// Stats for the deleted device are gone with it.
	resp, body = doReq(t, a.hc, http.MethodGet, base+"/device/"+d2.ID+"/stats", nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)

	// The last device cannot be deleted.
	resp, body = doReq(t, a.hc, http.MethodDelete, base+"/device/"+a.DeviceID, nil, nil)
	mustStatus(t, resp, body, http.StatusConflict)
	if m := decodeBody[map[string]string](t, body); m["code"] != "last_device" || !strings.Contains(m["error"], "at least one device") {
		t.Errorf("last device error = %v", m)
	}
	resp, body = doReq(t, a.hc, http.MethodDelete, base+"/device/doesnotexist", nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
	// Unknown profile API paths return 404 even with valid auth.
	resp, body = doReq(t, a.hc, http.MethodGet, e.srv.URL+"/api/profile/doesnotexist/stats", nil, nil)
	mustStatus(t, resp, body, http.StatusNotFound)

	// Remaining profile still works.
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+a.DeviceID, "", "ad.doubleclick.net", dns.TypeA)
	if resp.StatusCode != http.StatusOK || answerA(msg) != "0.0.0.0" {
		t.Errorf("remaining profile DoH = %d %q", resp.StatusCode, answerA(msg))
	}

	// Deleting the account removes profiles, sessions and history.
	resp, body = doReq(t, a.hc, http.MethodDelete, base, nil, nil)
	mustStatus(t, resp, body, http.StatusNoContent)
	cleared := false
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("account delete did not clear the cookie: %v", resp.Cookies())
	}
	resp, body = doReq(t, a.hc, http.MethodGet, base+"/devices", nil, nil)
	mustStatus(t, resp, body, http.StatusUnauthorized)
	resp, msg = doDoH(t, e.srv.URL, "/dns-query/"+a.DeviceID, "", "example.org", dns.TypeA)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted account profile DoH status = %d", resp.StatusCode)
	}
	resp, body = doJSON(t, newSessionClient(t), http.MethodPost, e.srv.URL+"/api/auth", map[string]string{"token": a.Key}, nil)
	mustStatus(t, resp, body, http.StatusNotFound)
}

package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAccountSessionsAndDevices(t *testing.T) {
	st := openTestStore(t)
	now := int64(1_800_000_000)
	if _, err := st.CreateAccount("a1", "hash1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccount("a2", "hash2", now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccount("a1", "hash3", now); err == nil {
		t.Fatal("duplicate account id must fail")
	}
	if _, err := st.CreateAccount("a3", "hash1", now); err == nil {
		t.Fatal("duplicate key hash must fail")
	}
	acc, err := st.GetAccountByKeyHash("hash1")
	if err != nil || acc.ID != "a1" || acc.CreatedAt != now {
		t.Fatalf("GetAccountByKeyHash = %+v, %v", acc, err)
	}
	if _, err := st.GetAccountByKeyHash("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := st.TouchAccount("a1", now+10, true); err != nil {
		t.Fatal(err)
	}
	acc, _ = st.GetAccountByKeyHash("hash1")
	if acc.LastSeenAt != now+10 || acc.LastLoginAt != now+10 {
		t.Fatalf("TouchAccount login: %+v", acc)
	}

	if err := st.CreateSession("sh1", "a1", now, now+100); err != nil {
		t.Fatal(err)
	}
	if aid, err := st.GetSessionAccount("sh1", now+50); err != nil || aid != "a1" {
		t.Fatalf("GetSessionAccount = %q, %v", aid, err)
	}
	if _, err := st.GetSessionAccount("sh1", now+100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session should not resolve, got %v", err)
	}
	if _, err := st.GetSessionAccount("sh1", now+101); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired session resolved")
	}
	if err := st.DeleteSession("sh1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSessionAccount("sh1", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted session resolved")
	}

	dev := Device{ID: "p1", AccountID: "a1", Name: "Laptop", Icon: "laptop", Lists: []string{"oisd-big"}, PresetID: "standard", PolicyModules: map[string]bool{"gambling": false}}
	created, err := st.CreateDevice(dev, 2)
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	if created.ProfileID != "p1" || created.RulesVersion != 1 || created.RulesUpdatedAt != created.CreatedAt || created.DNSProvider != "automatic" {
		t.Fatalf("defaults not applied: %+v", created)
	}
	// ProfileID column is separate from id; callers may fill both or only one.
	if _, err := st.CreateDevice(Device{ID: "p2", AccountID: "a1", Name: "Phone", Icon: "phone"}, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDevice(Device{ID: "p3", AccountID: "a1", Name: "TV", Icon: "tv"}, 2); !errors.Is(err, ErrDeviceLimit) {
		t.Fatalf("expected ErrDeviceLimit, got %v", err)
	}
	devs, err := st.ListDevices("a1")
	if err != nil || len(devs) != 2 {
		t.Fatalf("ListDevices = %d, %v", len(devs), err)
	}
	if n, _ := st.CountDevices("a1"); n != 2 {
		t.Fatalf("CountDevices = %d", n)
	}

	// Config update bumps rules_version monotonically, even for the same timestamp.
	cfg := DeviceConfig{Lists: []string{"oisd-big", "hagezi-tif"}, CustomRules: "||bad.example^", DNSProvider: "privacy", PresetID: "custom", PolicyModules: map[string]bool{"gambling": true}}
	upd, err := st.UpdateDeviceConfig("p1", "a1", cfg, now)
	if err != nil {
		t.Fatal(err)
	}
	if upd.RulesVersion <= 1 || upd.CustomRules != cfg.CustomRules || len(upd.Lists) != 2 || !upd.PolicyModules["gambling"] {
		t.Fatalf("updated device = %+v", upd)
	}
	if upd.RulesUpdatedAt != now {
		t.Fatalf("RulesUpdatedAt = %d, want %d", upd.RulesUpdatedAt, now)
	}
	upd2, err := st.UpdateDeviceConfig("p1", "", cfg, now)
	if err != nil || upd2.RulesVersion <= upd.RulesVersion {
		t.Fatalf("second update: version %d -> %d, err %v", upd.RulesVersion, upd2.RulesVersion, err)
	}
	if _, err := st.UpdateDeviceConfig("p1", "a2", cfg, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account config update must fail with ErrNotFound, got %v", err)
	}
	if _, err := st.UpdateDeviceConfig("missing", "a1", cfg, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device update: %v", err)
	}
	got, _ := st.GetDevice("p1")
	if got.RulesVersion != upd2.RulesVersion || got.PresetID != "custom" || got.DNSProvider != "privacy" {
		t.Fatalf("persisted device = %+v", got)
	}

	// Metadata update.
	meta, err := st.UpdateDeviceMeta("p1", "a1", "Work Laptop", "laptop")
	if err != nil || meta.Name != "Work Laptop" || meta.Lists[0] != "oisd-big" {
		t.Fatalf("UpdateDeviceMeta = %+v, %v", meta, err)
	}
	if _, err := st.UpdateDeviceMeta("p1", "a2", "X", "laptop"); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-account meta update must fail")
	}

	// BumpAllRules moves every device forward.
	all, err := st.BumpAllRules(now + 5)
	if err != nil || len(all) != 2 {
		t.Fatalf("BumpAllRules = %d devices, %v", len(all), err)
	}
	for _, d := range all {
		if d.RulesVersion <= now+5 && d.RulesVersion <= upd2.RulesVersion {
			t.Errorf("device %s version not bumped: %d", d.ID, d.RulesVersion)
		}
	}
}

func TestDeleteDeviceAndAccount(t *testing.T) {
	st := openTestStore(t)
	now := int64(1_800_000_000)
	_, _ = st.CreateAccount("a1", "h1", now)
	_, _ = st.CreateAccount("a2", "h2", now)
	_, _ = st.CreateDevice(Device{ID: "p1", AccountID: "a1", Name: "One"}, 3)
	_, _ = st.CreateDevice(Device{ID: "p2", AccountID: "a1", Name: "Two"}, 3)
	_, _ = st.CreateDevice(Device{ID: "p3", AccountID: "a2", Name: "Other"}, 3)

	if err := st.DeleteDevice("p1", "a2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account delete: %v", err)
	}
	if err := st.DeleteDevice("missing", "a1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing delete: %v", err)
	}
	if err := st.InsertLogs([]LogRecord{{QueryEntry: QueryEntry{ProfileID: "p1", Domain: "x.example", QueryType: "A", Action: "blocked", Timestamp: now}, AccountID: "a1"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDevice("p1", "a1"); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}
	// Deleting p1 removed its logs.
	page, _ := st.ListQueries(Scope{AccountID: "a1", DeviceID: "p1"}, QueryFilter{}, now)
	if len(page.Entries) != 0 {
		t.Fatalf("logs for deleted device remain: %+v", page.Entries)
	}
	// p2 is now the last device of a1 and cannot be deleted.
	if err := st.DeleteDevice("p2", "a1"); !errors.Is(err, ErrLastDevice) {
		t.Fatalf("expected ErrLastDevice, got %v", err)
	}
	// Cascade: sessions and devices go with the account, logs are removed explicitly.
	_, _ = st.CreateDevice(Device{ID: "p4", AccountID: "a1", Name: "Again"}, 3)
	_ = st.CreateSession("sess", "a1", now, now+1000)
	_ = st.InsertLogs([]LogRecord{{QueryEntry: QueryEntry{ProfileID: "p4", Domain: "y.example", QueryType: "A", Action: "allowed", Timestamp: now}, AccountID: "a1"}})
	if err := st.DeleteAccount("a1"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if err := st.DeleteAccount("a1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if devs, _ := st.ListDevices("a1"); len(devs) != 0 {
		t.Fatalf("devices remain after account delete: %+v", devs)
	}
	if _, err := st.GetSessionAccount("sess", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session remains after account delete: %v", err)
	}
	if page, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{}, now); len(page.Entries) != 0 {
		t.Fatalf("logs remain after account delete: %+v", page.Entries)
	}
	if exists, _ := st.AccountExists("a2"); !exists {
		t.Fatal("other account was deleted")
	}
}

func TestQueriesStatsAndProof(t *testing.T) {
	st := openTestStore(t)
	now := int64(1_800_000_000)
	_, _ = st.CreateAccount("a1", "h1", now)
	_, _ = st.CreateAccount("a2", "h2", now)
	_, _ = st.CreateDevice(Device{ID: "p1", AccountID: "a1", Name: "One"}, 3)
	_, _ = st.CreateDevice(Device{ID: "p2", AccountID: "a1", Name: "Two"}, 3)
	_, _ = st.CreateDevice(Device{ID: "p9", AccountID: "a2", Name: "Other"}, 3)

	// Inserted oldest-first: query_logs.id grows with arrival order and pages
	// are ordered newest-first by id.
	records := []LogRecord{
		{QueryEntry: QueryEntry{ProfileID: "p1", Domain: "example.org", QueryType: "HTTPS", Action: "allowed", LatencyMs: 4.0, Timestamp: now - 4000}, AccountID: "a1", TsNs: (now - 4000) * 1e9},
		{QueryEntry: QueryEntry{ProfileID: "p1", Domain: "ads.example", QueryType: "A", Action: "blocked", MatchedList: "OISD Big", LatencyMs: 0.8, Timestamp: now - 60}, AccountID: "a1", TsNs: (now - 60) * 1e9},
		{QueryEntry: QueryEntry{ProfileID: "p1", Domain: "example.org", QueryType: "A", Action: "allowed", LatencyMs: 3.5, Timestamp: now - 30}, AccountID: "a1", TsNs: (now - 30) * 1e9},
		{QueryEntry: QueryEntry{ProfileID: "p2", Domain: "ads.example", QueryType: "AAAA", Action: "blocked", MatchedList: "OISD Big", LatencyMs: 0.5, Timestamp: now - 20}, AccountID: "a1", TsNs: (now - 20) * 1e9},
		{QueryEntry: QueryEntry{ProfileID: "p9", Domain: "other.example", QueryType: "A", Action: "blocked", MatchedList: "Custom rule", Timestamp: now - 10}, AccountID: "a2", TsNs: (now - 10) * 1e9},
	}
	if err := st.InsertLogs(records); err != nil {
		t.Fatalf("InsertLogs: %v", err)
	}
	for i, r := range records {
		if r.ID == 0 {
			t.Errorf("record %d has no ID after insert", i)
		}
	}

	// Device scope pagination + search + action filters.
	scope := Scope{AccountID: "a1", DeviceID: "p1"}
	p1, err := st.ListQueries(scope, QueryFilter{Limit: 1}, now)
	if err != nil || len(p1.Entries) != 1 || p1.NextCursor == "" {
		t.Fatalf("page1 = %+v, %v", p1, err)
	}
	if p1.Entries[0].Domain != "example.org" || p1.Entries[0].DeviceID != "p1" || p1.Entries[0].QueryType != "A" {
		t.Fatalf("newest entry first expected, got %+v", p1.Entries[0])
	}
	p2, _ := st.ListQueries(scope, QueryFilter{Limit: 1, Cursor: mustInt(t, p1.NextCursor)}, now)
	if len(p2.Entries) != 1 || p2.Entries[0].ID >= p1.Entries[0].ID || p2.NextCursor == "" {
		t.Fatalf("page2 = %+v (cursor %s)", p2, p1.NextCursor)
	}
	p3, _ := st.ListQueries(scope, QueryFilter{Limit: 1, Cursor: mustInt(t, p2.NextCursor)}, now)
	if len(p3.Entries) != 1 || p3.Entries[0].ID >= p2.Entries[0].ID || p3.Entries[0].Domain != "example.org" || p3.NextCursor != "" {
		t.Fatalf("page3 = %+v", p3)
	}
	blocked, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{Action: "blocked"}, now)
	if len(blocked.Entries) != 2 {
		t.Fatalf("account-wide blocked entries = %d", len(blocked.Entries))
	}
	found, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{Search: "ADS"}, now)
	if len(found.Entries) != 2 {
		t.Fatalf("search ADS entries = %d", len(found.Entries))
	}
	literal, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{Search: "%"}, now)
	if len(literal.Entries) != 0 {
		t.Fatalf("LIKE wildcard must be escaped, got %d entries", len(literal.Entries))
	}
	recent, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{Since: now - 600}, now)
	if len(recent.Entries) != 3 {
		t.Fatalf("since filter entries = %d", len(recent.Entries))
	}
	if lim, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{Limit: 500}, now); len(lim.Entries) != 4 {
		t.Fatalf("limit clamp changed results: %d", len(lim.Entries))
	}

	// Stats: 24h device scope.
	s24, err := st.Stats(scope, "24h", 24, now)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	// Device p1 has three queries in the 24h window (p2's query is excluded).
	if s24.Window != "24h" || s24.WindowHours != 24 || s24.TotalQueries != 3 || s24.BlockedCount != 1 || s24.AllowedCount != 2 {
		t.Fatalf("stats totals = %+v", s24)
	}
	if s24.BlockRate != 33.3 {
		t.Errorf("block rate = %v, want 33.3", s24.BlockRate)
	}
	if s24.QueryTypes["A"] != 2 || s24.QueryTypes["HTTPS"] != 1 || s24.BlockSources["OISD Big"] != 1 {
		t.Errorf("stats maps: types=%v sources=%v", s24.QueryTypes, s24.BlockSources)
	}
	var sumTotal, sumBlocked int64
	if len(s24.QueriesOverTime) != statsBuckets {
		t.Fatalf("buckets = %d", len(s24.QueriesOverTime))
	}
	for i, b := range s24.QueriesOverTime {
		sumTotal += b.Total
		sumBlocked += b.Blocked
		if i > 0 && b.Ts <= s24.QueriesOverTime[i-1].Ts {
			t.Errorf("bucket timestamps not increasing at %d", i)
		}
	}
	if sumTotal != 3 || sumBlocked != 1 {
		t.Errorf("bucket sums = %d/%d", sumTotal, sumBlocked)
	}
	if len(s24.TopBlocked) != 1 || s24.TopBlocked[0].Domain != "ads.example" || s24.TopBlocked[0].Count != 1 || len(s24.TopBlocked[0].Hourly) != statsBuckets {
		t.Errorf("top blocked = %+v", s24.TopBlocked)
	}
	if len(s24.TopAllowed) != 1 || s24.TopAllowed[0].Domain != "example.org" || s24.TopAllowed[0].Count != 2 {
		t.Errorf("top allowed = %+v", s24.TopAllowed)
	}
	// example.org queries: now-30 lands in the last 1h bucket (23), now-4000 in bucket 22.
	if s24.TopAllowed[0].Hourly[22] != 1 || s24.TopAllowed[0].Hourly[23] != 1 {
		t.Errorf("hourly buckets = %v, want 1 in buckets 22 and 23", s24.TopAllowed[0].Hourly)
	}

	// 1h window excludes the now-4000 entry.
	s1, _ := st.Stats(scope, "1h", 24, now)
	if s1.Window != "1h" || s1.WindowHours != 1 || s1.TotalQueries != 2 || s1.BlockedCount != 1 || s1.AllowedCount != 1 {
		t.Errorf("1h stats = %+v", s1)
	}
	if s1.TopAllowed[0].Count != 1 {
		t.Errorf("1h top allowed = %+v", s1.TopAllowed)
	}
	// Requested windows are clamped to retention.
	sWide, _ := st.Stats(scope, "48h", 24, now)
	if sWide.Window != "24h" || sWide.WindowHours != 24 {
		t.Errorf("clamped stats = %s/%d", sWide.Window, sWide.WindowHours)
	}
	if sBad, _ := st.Stats(scope, "bogus", 24, now); sBad.WindowHours != 24 {
		t.Errorf("invalid window should default to 24h, got %d", sBad.WindowHours)
	}
	// Empty scope returns zero-values, not errors.
	sEmpty, err := st.Stats(Scope{AccountID: "a1", DeviceID: "nope"}, "24h", 24, now)
	if err != nil || sEmpty.TotalQueries != 0 || sEmpty.BlockRate != 0 || len(sEmpty.TopBlocked) != 0 || len(sEmpty.TopAllowed) != 0 {
		t.Errorf("empty stats = %+v, %v", sEmpty, err)
	}

	// Domain stats.
	ds, err := st.DomainStats(scope, "ads.example", "24h", 24, now)
	if err != nil {
		t.Fatal(err)
	}
	if ds.TotalQueries != 1 || ds.BlockedCount != 1 || ds.AllowedCount != 0 || ds.BlockRate != 100 || ds.Action != "blocked" {
		t.Errorf("domain stats = %+v", ds)
	}
	if ds.Sources["OISD Big"] != 1 || ds.QueryTypes["A"] != 1 || ds.LatencyAvgMs != 0.8 || ds.FirstSeen != now-60 || ds.LastSeen != now-60 || len(ds.Devices) != 1 {
		t.Errorf("domain stats detail = %+v", ds)
	}
	dsAllowed, _ := st.DomainStats(scope, "example.org", "24h", 24, now)
	if dsAllowed.Action != "allowed" || dsAllowed.TotalQueries != 2 || dsAllowed.Sources["—"] != 2 {
		t.Errorf("allowed domain stats = %+v", dsAllowed)
	}
	dsNone, err := st.DomainStats(scope, "unknown.example", "24h", 24, now)
	if err != nil || dsNone.Action != "none" || dsNone.TotalQueries != 0 {
		t.Errorf("unknown domain stats = %+v, %v", dsNone, err)
	}
	// Domain scope across p1+p2 is "mixed" for ads.example.
	dsMixed, _ := st.DomainStats(Scope{AccountID: "a1"}, "ads.example", "24h", 24, now)
	if dsMixed.TotalQueries != 2 || dsMixed.BlockedCount != 2 || dsMixed.Action != "blocked" || len(dsMixed.Devices) != 2 {
		t.Errorf("account domain stats = %+v", dsMixed)
	}

	// Domain map is scoped and ordered by count.
	dm, err := st.DomainMap(Scope{AccountID: "a1"}, 24, now)
	if err != nil || len(dm) != 2 {
		t.Fatalf("DomainMap = %+v, %v", dm, err)
	}
	// Both domains have two queries; ties sort by domain name ascending.
	if dm[0].Domain != "ads.example" || dm[0].Action != "blocked" || dm[0].Count != 2 || dm[0].BlockedCount != 2 {
		t.Errorf("DomainMap[0] = %+v", dm[0])
	}
	if dm[1].Domain != "example.org" || dm[1].Action != "allowed" || dm[1].Count != 2 || dm[1].BlockedCount != 0 {
		t.Errorf("DomainMap[1] = %+v", dm[1])
	}
	if dm2, _ := st.DomainMap(Scope{AccountID: "a1", DeviceID: "p2"}, 24, now); len(dm2) != 1 || dm2[0].Action != "blocked" {
		t.Errorf("device DomainMap = %+v", dm2)
	}

	// Proof aggregates only non-identifying daily counters, including a2's log.
	proof, err := st.Proof(90, now)
	if err != nil {
		t.Fatal(err)
	}
	if proof.BlockedQueries != 3 || proof.TotalAccounts != 2 || proof.WindowDays != 90 || proof.BlockedQueriesLabel != "3" || !proof.ServiceHealthy {
		t.Errorf("proof = %+v", proof)
	}

	// Delete queries is scoped.
	deleted, err := st.DeleteQueries(scope)
	if err != nil || deleted != 3 {
		t.Fatalf("DeleteQueries = %d, %v", deleted, err)
	}
	// p2's entry belongs to the same account but a different device, so it stays.
	if left, _ := st.ListQueries(Scope{AccountID: "a1"}, QueryFilter{}, now); len(left.Entries) != 1 || left.Entries[0].DeviceID != "p2" {
		t.Errorf("a1 entries after device history delete = %+v", left.Entries)
	}
	if n, err := st.DeleteQueries(Scope{AccountID: "a1"}); err != nil || n != 1 {
		t.Errorf("account-wide DeleteQueries = %d, %v", n, err)
	}
	if other, _ := st.ListQueries(Scope{AccountID: "a2"}, QueryFilter{}, now); len(other.Entries) != 1 {
		t.Errorf("other account logs were touched: %d", len(other.Entries))
	}
	// Deleting a2's logs does not erase daily aggregate proof counters.
	if _, err := st.DeleteAccountQueries("a2"); err != nil {
		t.Fatal(err)
	}
	if proof2, _ := st.Proof(90, now); proof2.BlockedQueries != 3 || proof2.TotalAccounts != 2 {
		t.Errorf("proof changed after history delete: %+v", proof2)
	}
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			t.Fatalf("not an int: %q", s)
		}
		n = n*10 + int64(r-'0')
	}
	return n
}

func TestCleanup(t *testing.T) {
	st := openTestStore(t)
	now := int64(1_800_000_000)
	day := int64(86400)

	// Old unused account: created 40 days ago, never logged in, one untouched device.
	old := now - 40*day
	_, _ = st.CreateAccount("unused", "h-unused", old)
	_, _ = st.CreateDevice(Device{ID: "pu", AccountID: "unused", Name: "My Device", Icon: "desktop", CreatedAt: old, Lists: []string{"oisd-big"}, PresetID: "standard", RulesVersion: 1, RulesUpdatedAt: old}, 3)
	// Old account that logged in: kept.
	_, _ = st.CreateAccount("loggedin", "h-login", old)
	_ = st.TouchAccount("loggedin", now-10*day, true)
	_, _ = st.CreateDevice(Device{ID: "pl", AccountID: "loggedin", Name: "My Device", CreatedAt: old, RulesVersion: 1, RulesUpdatedAt: old}, 3)
	// Old account with a second device: kept.
	_, _ = st.CreateAccount("twodev", "h-two", old)
	_, _ = st.CreateDevice(Device{ID: "pt1", AccountID: "twodev", Name: "One", CreatedAt: old, RulesVersion: 1, RulesUpdatedAt: old}, 3)
	_, _ = st.CreateDevice(Device{ID: "pt2", AccountID: "twodev", Name: "Two", CreatedAt: old, RulesVersion: 1, RulesUpdatedAt: old}, 3)
	// Old account that changed rules: kept.
	_, _ = st.CreateAccount("changed", "h-changed", old)
	_, _ = st.CreateDevice(Device{ID: "pc", AccountID: "changed", Name: "One", CreatedAt: old, RulesVersion: 2, RulesUpdatedAt: old}, 3)
	// Fresh unused account: kept (younger than 30 days).
	_, _ = st.CreateAccount("fresh", "h-fresh", now-5*day)
	_, _ = st.CreateDevice(Device{ID: "pf", AccountID: "fresh", Name: "One", CreatedAt: now - 5*day, RulesVersion: 1, RulesUpdatedAt: now - 5*day}, 3)

	// Logs: two old rows (expired at 24h retention), one recent row.
	_ = st.InsertLogs([]LogRecord{
		{QueryEntry: QueryEntry{ProfileID: "pl", Domain: "old.example", QueryType: "A", Action: "blocked", Timestamp: now - 30*3600}, AccountID: "loggedin"},
		{QueryEntry: QueryEntry{ProfileID: "pl", Domain: "veryold.example", QueryType: "A", Action: "blocked", Timestamp: now - 3*day}, AccountID: "loggedin"},
		{QueryEntry: QueryEntry{ProfileID: "pl", Domain: "new.example", QueryType: "A", Action: "allowed", Timestamp: now - 60}, AccountID: "loggedin"},
	})
	_ = st.CreateSession("expired", "loggedin", now-100*day, now-1)
	_ = st.CreateSession("valid", "loggedin", now, now+day)

	res, err := st.Cleanup(now, 24)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if res.ExpiredQueries != 2 || res.ExpiredSessions != 1 || res.UnusedAccounts != 1 {
		t.Fatalf("cleanup result = %+v", res)
	}
	if exists, _ := st.AccountExists("unused"); exists {
		t.Error("unused old account should be removed")
	}
	for _, id := range []string{"loggedin", "twodev", "changed", "fresh"} {
		if exists, _ := st.AccountExists(id); !exists {
			t.Errorf("account %s should be kept", id)
		}
	}
	if _, err := st.GetSessionAccount("expired", now); !errors.Is(err, ErrNotFound) {
		t.Error("expired session should be removed")
	}
	if aid, err := st.GetSessionAccount("valid", now); err != nil || aid != "loggedin" {
		t.Error("valid session should be kept")
	}
	page, _ := st.ListQueries(Scope{AccountID: "loggedin"}, QueryFilter{}, now)
	if len(page.Entries) != 1 || page.Entries[0].Domain != "new.example" {
		t.Errorf("retained queries = %+v", page.Entries)
	}
	// Daily aggregates survive query cleanup (proof keeps working).
	if proof, _ := st.Proof(90, now); proof.BlockedQueries != 2 {
		t.Errorf("proof after cleanup = %+v", proof)
	}
}

func TestMetaAndProofLabels(t *testing.T) {
	st := openTestStore(t)
	if v, err := st.GetMeta("missing"); err != nil || v != 0 {
		t.Fatalf("GetMeta missing = %d, %v", v, err)
	}
	if _, err := st.DB().Exec(`INSERT INTO meta (key, value) VALUES ('k', 7)`); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.GetMeta("k"); v != 7 {
		t.Fatalf("GetMeta = %d", v)
	}
	// Large day sums format as compact labels.
	_, _ = st.DB().Exec(`INSERT INTO daily_stats (day, total, blocked) VALUES ('2027-01-01', 2000000, 1500000000)`)
	proof, err := st.Proof(90, int64(1_800_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if proof.BlockedQueriesLabel != "1.5B" {
		t.Errorf("label = %q", proof.BlockedQueriesLabel)
	}
	// Old days (>100 days) are pruned by Cleanup.
	if _, err := st.Cleanup(int64(1_800_000_000)+200*86400, 24); err != nil {
		t.Fatal(err)
	}
	if proof, _ := st.Proof(90, int64(1_800_000_000)+200*86400); proof.BlockedQueries != 0 {
		t.Errorf("old daily stats were not pruned: %+v", proof)
	}
}

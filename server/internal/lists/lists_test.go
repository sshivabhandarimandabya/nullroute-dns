package lists

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCatalog(t *testing.T, files map[string]string, manifest Manifest) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testManifest(lists ...ListMeta) Manifest {
	return Manifest{Version: 1, UpdatedAt: "2026-01-02T03:04:05Z", Lists: lists}
}

func TestOpenAndMatch(t *testing.T) {
	dir := writeCatalog(t, map[string]string{
		"ads.domains":   "ads.example.com\ntracker.example.net\n",
		"adult.domains": "adult.example.org\n",
	}, testManifest(
		ListMeta{ID: "ads", Name: "Ads List", Category: "ads", Audience: "general", Default: true},
		ListMeta{ID: "adult", Name: "Adult List", Category: "adult", Audience: "general"},
	))
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cat := st.Snapshot()
	if len(cat.Lists()) != 2 || cat.TotalDomains() != 3 {
		t.Fatalf("unexpected catalog: %d lists, %d domains", len(cat.Lists()), cat.TotalDomains())
	}
	if got, want := cat.DefaultIDs(), []string{"ads"}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("DefaultIDs = %v", got)
	}
	if !cat.Has("ads") || cat.Has("missing") {
		t.Fatal("Has mismatch")
	}
	if cat.Name("ads") != "Ads List" || cat.Name("missing") != "missing" {
		t.Fatal("Name mismatch")
	}
	if !cat.UpdatedAt().Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("UpdatedAt = %v", cat.UpdatedAt())
	}

	match := []struct {
		list, domain string
		want         bool
	}{
		{"ads", "ads.example.com", true},
		{"ads", "a.b.ads.example.com", true},
		{"ads", "ADS.EXAMPLE.COM.", true},
		{"ads", "tracker.example.net", true},
		{"ads", "notads.example.com", false},
		{"ads", "example.com", false},
		{"ads", "com", false},
		{"ads", "ads.example.com.evil.org", false},
		{"adult", "adult.example.org", true},
		{"adult", "ads.example.com", false},
		{"missing", "ads.example.com", false},
	}
	for _, tc := range match {
		if got := cat.Match(tc.list, tc.domain); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.list, tc.domain, got, tc.want)
		}
	}
	// Lists must never match bare TLDs even if a malformed file has one.
	dir2 := writeCatalog(t, map[string]string{"weird.domains": "com\n"}, testManifest(ListMeta{ID: "weird", Name: "Weird"}))
	st2, err := Open(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Snapshot().Match("weird", "example.com") {
		t.Fatal("single-label entry must not match every .com domain")
	}
}

func TestCategoriesAndOrder(t *testing.T) {
	dir := writeCatalog(t, map[string]string{}, testManifest(
		ListMeta{ID: "oisd-big", Name: "OISD Big", Category: "ads", Audience: "general", Default: true},
		ListMeta{ID: "adv-ads", Name: "Advanced Ads", Category: "ads", Audience: "advanced"},
		ListMeta{ID: "fb-priv", Name: "Privacy", Category: "privacy", Audience: "general"},
		ListMeta{ID: "mal", Name: "Malware", Category: "malware", Audience: "general"},
		ListMeta{ID: "adult", Name: "Adult", Category: "adult", Audience: "general"},
	))
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat := st.Snapshot()
	gotGeneral := cat.IDsByCategory(true, "ads", "privacy", "malware")
	want := []string{"oisd-big", "fb-priv", "mal"}
	if strings.Join(gotGeneral, ",") != strings.Join(want, ",") {
		t.Fatalf("IDsByCategory(skipAdvanced) = %v, want %v", gotGeneral, want)
	}
	all := cat.IDsByCategory(false, "ads")
	if strings.Join(all, ",") != "oisd-big,adv-ads" {
		t.Fatalf("IDsByCategory(ads) = %v", all)
	}
	if ids := cat.AllIDs(); len(ids) != 5 || ids[4] != "adult" {
		t.Fatalf("AllIDs = %v", ids)
	}
	// Mutating the returned slice must not corrupt the catalog.
	ids := cat.AllIDs()
	ids[0] = "hacked"
	if cat.AllIDs()[0] != "oisd-big" {
		t.Fatal("AllIDs must return a copy")
	}
}

func TestReloadIfChanged(t *testing.T) {
	dir := writeCatalog(t, map[string]string{"ads.domains": "one.example.com\n"}, testManifest(
		ListMeta{ID: "ads", Name: "Ads", Category: "ads", Audience: "general"},
	))
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := st.ReloadIfChanged(); err != nil || changed {
		t.Fatalf("unchanged reload: changed=%v err=%v", changed, err)
	}
	// Rewrite domain file and manifest (larger size guarantees detection).
	if err := os.WriteFile(filepath.Join(dir, "ads.domains"), []byte("one.example.com\ntwo.example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := testManifest(ListMeta{ID: "ads", Name: "Ads", Category: "ads", Audience: "general"})
	m.UpdatedAt = "2026-01-03T00:00:00Z"
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := st.ReloadIfChanged()
	if err != nil || !changed {
		t.Fatalf("changed reload: changed=%v err=%v", changed, err)
	}
	if !st.Snapshot().Match("ads", "two.example.com") {
		t.Fatal("reloaded catalog does not contain new domain")
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil {
		t.Fatal("expected error for missing manifest")
	}
	check := func(name string, manifest Manifest) {
		t.Helper()
		dir := writeCatalog(t, map[string]string{}, manifest)
		if _, err := Open(dir); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
	check("bad version", Manifest{Version: 2, Lists: []ListMeta{{ID: "a"}}})
	check("no lists", Manifest{Version: 1})
	check("missing id", Manifest{Version: 1, Lists: []ListMeta{{Name: "x"}}})
	check("duplicate id", Manifest{Version: 1, Lists: []ListMeta{{ID: "a"}, {ID: "a"}}})
	check("path traversal", Manifest{Version: 1, Lists: []ListMeta{{ID: "a", File: "../secret"}}})
}

func TestMissingListFileIsEmpty(t *testing.T) {
	dir := writeCatalog(t, map[string]string{}, testManifest(ListMeta{ID: "empty", Name: "Empty"}))
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cat := st.Snapshot()
	if cat.Match("empty", "example.com") || cat.TotalDomains() != 0 {
		t.Fatal("missing list file should behave as an empty list")
	}
	if metas := cat.Lists(); len(metas) != 1 || metas[0].Domains != 0 || metas[0].File != "empty.domains" {
		t.Fatalf("unexpected metadata: %+v", metas)
	}
}

func TestReadDomainsSortsAndDedupes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.domains")
	if err := os.WriteFile(path, []byte("b.example\na.example\n\nb.example\nc.example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readDomains(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a.example,b.example,c.example" {
		t.Fatalf("readDomains = %v", got)
	}
}

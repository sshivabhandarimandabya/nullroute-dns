package policy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nullroutedns/server/internal/lists"
)

// testCatalog writes a small filter-list catalog and loads it through the real
// lists loader so policy tests exercise the same metadata format as production.
func testCatalog(t *testing.T) *lists.Catalog {
	t.Helper()
	dir := t.TempDir()
	type entry struct {
		id, name, category, audience string
		def                          bool
		domains                      string
	}
	entries := []entry{
		{"oisd-big", "OISD Big", "ads", "general", true, "tracker.example\nads.example\n"},
		{"hagezi-tif", "HaGeZi TIF Mini", "malware", "general", true, "malware.example\n"},
		{"ads-advanced", "Advanced Ads", "ads", "advanced", false, "advanced.example\n"},
		{"hagezi-pro", "HaGeZi Multi PRO", "ads", "advanced", false, "pro.example\n"},
		{"firebog-privacy", "EasyPrivacy", "privacy", "general", false, "privacy.example\n"},
		{"hagezi-nsfw", "HaGeZi NSFW", "adult", "general", false, "adult.example\n"},
		{"hagezi-gambling", "HaGeZi Gambling", "gambling", "general", false, "gambling.example\n"},
		{"hagezi-social", "HaGeZi Social", "social", "general", false, "social.example\n"},
		{"fakenews", "Fake News", "fakenews", "advanced", false, "fakenews.example\n"},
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
	st, err := lists.Open(dir)
	if err != nil {
		t.Fatalf("lists.Open: %v", err)
	}
	return st.Snapshot()
}

func ids(p Preset) string { return strings.Join(p.ListIDs, ",") }

func TestBuildConfigPresetsAndModules(t *testing.T) {
	cat := testCatalog(t)
	cfg := BuildConfig(cat, 1000, 3, 24)
	if cfg.CustomRulesLimit != 1000 || cfg.DeviceLimit != 3 || cfg.QueryRetentionHours != 24 {
		t.Fatalf("limits not propagated: %+v", cfg)
	}
	if len(cfg.DNSProviders) != 5 || cfg.DNSProviders[0].ID != "automatic" {
		t.Fatalf("unexpected DNS providers: %+v", cfg.DNSProviders)
	}
	if len(cfg.Presets) != 3 {
		t.Fatalf("expected 3 presets, got %d", len(cfg.Presets))
	}
	standard, family, strict := cfg.Presets[0], cfg.Presets[1], cfg.Presets[2]
	if standard.ID != PresetStandard || ids(standard) != "oisd-big,hagezi-tif" {
		t.Errorf("standard preset = %s: %s", standard.ID, ids(standard))
	}
	// Family = defaults + general ads/privacy/malware lists, never advanced ones.
	if family.ID != PresetFamily || ids(family) != "oisd-big,hagezi-tif,firebog-privacy" {
		t.Errorf("family preset = %s: %s", family.ID, ids(family))
	}
	if strict.ID != PresetStrict || len(strict.ListIDs) != len(cat.AllIDs()) {
		t.Errorf("strict preset = %s: %v", strict.ID, strict.ListIDs)
	}
	if len(cfg.Modules) != 3 {
		t.Fatalf("expected 3 modules, got %d", len(cfg.Modules))
	}
	wantModules := map[string]string{
		"adult-content": "hagezi-nsfw", "gambling": "hagezi-gambling", "social-apps": "hagezi-social",
	}
	for _, m := range cfg.Modules {
		if strings.Join(m.ListIDs, ",") != wantModules[m.ID] {
			t.Errorf("module %s list_ids = %v", m.ID, m.ListIDs)
		}
		if m.Label == "" || m.Description == "" {
			t.Errorf("module %s lacks label/description", m.ID)
		}
	}
	// Empty catalog lists must serialize as [] rather than null.
	emptyDir := t.TempDir()
	raw, _ := json.Marshal(lists.Manifest{Version: 1, Lists: []lists.ListMeta{{ID: "x", Name: "X", Category: "other"}}})
	_ = os.WriteFile(filepath.Join(emptyDir, "manifest.json"), raw, 0o644)
	est, err := lists.Open(emptyDir)
	if err != nil {
		t.Fatal(err)
	}
	ecfg := BuildConfig(est.Snapshot(), 1, 1, 1)
	for _, p := range ecfg.Presets {
		if p.ListIDs == nil {
			t.Errorf("preset %s has nil ListIDs", p.ID)
		}
	}
	if ecfg.Modules[0].ListIDs == nil {
		t.Error("module ListIDs must be an empty slice, not nil")
	}
}

func TestEffectiveListIDs(t *testing.T) {
	cat := testCatalog(t)
	got := EffectiveListIDs(cat, []string{"hagezi-pro", "oisd-big", "bogus", "oisd-big"}, map[string]bool{
		"gambling": true, "adult-content": false, "social-apps": true, "unknown": true,
	})
	want := "oisd-big,hagezi-pro,hagezi-gambling,hagezi-social"
	if strings.Join(got, ",") != want {
		t.Fatalf("EffectiveListIDs = %v, want %s", got, want)
	}
	if none := EffectiveListIDs(cat, nil, nil); len(none) != 0 {
		t.Fatalf("expected no lists, got %v", none)
	}
}

func TestNormalizeModulesAndValidators(t *testing.T) {
	got := NormalizeModules(map[string]bool{"gambling": true, "unknown": true})
	if !got["gambling"] || got["adult-content"] || got["social-apps"] || len(got) != 3 {
		t.Fatalf("NormalizeModules = %v", got)
	}
	for _, p := range []string{"automatic", "privacy", "security", "performance", "filtering"} {
		if !ValidDNSProvider(p) {
			t.Errorf("ValidDNSProvider(%q) = false", p)
		}
	}
	for _, p := range []string{"", "Automatic", "bogus"} {
		if ValidDNSProvider(p) {
			t.Errorf("ValidDNSProvider(%q) = true", p)
		}
	}
	for _, p := range []string{"standard", "family", "strict", "custom"} {
		if !ValidPreset(p) {
			t.Errorf("ValidPreset(%q) = false", p)
		}
	}
	for _, p := range []string{"", "default", "max"} {
		if ValidPreset(p) {
			t.Errorf("ValidPreset(%q) = true", p)
		}
	}
}

func TestNormalizeDomain(t *testing.T) {
	valid := map[string]string{
		"Example.COM": "example.com", "  sub.example.com. ": "sub.example.com",
		"*.wild.example.com": "wild.example.com", "a_b.example.com": "a_b.example.com",
	}
	for in, want := range valid {
		got, err := NormalizeDomain(in)
		if err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "com", "localhost", "a b.com", "bad-.com", "-bad.com", "a..b.com",
		"example.com/path", "user@example.com", "*.", strings.Repeat("a", 64) + ".com",
		"foo_bar", "example.com:53",
	} {
		if got, err := NormalizeDomain(in); err == nil {
			t.Errorf("NormalizeDomain(%q) = %q, want error", in, got)
		}
	}
}

func TestParseRulesAndCleanRules(t *testing.T) {
	text := `
# comment
! adblock comment
||ads.example.com^
@@||allowed.example.com^
*.Wild.Example.com
example.org
||ads.example.com^
@@ ||spaced.example.com^
`
	clean, err := CleanRules(text, 100)
	if err != nil {
		t.Fatalf("CleanRules: %v", err)
	}
	want := "||ads.example.com^\n@@||allowed.example.com^\n||wild.example.com^\n||example.org^\n@@||spaced.example.com^"
	if clean != want {
		t.Fatalf("CleanRules =\n%s\nwant\n%s", clean, want)
	}
	if empty, err := CleanRules("\n# only comments\n", 10); err != nil || empty != "" {
		t.Fatalf("empty rules = %q, %v", empty, err)
	}
	if _, err := CleanRules("||a.example^\n||b.example^\n||c.example^", 2); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("expected limit error, got %v", err)
	}
	invalid := map[string]string{
		"not a domain":               "rule on line 1",
		"||missing-caret.example":    "adblock-style",
		"caret-only.example^":        "adblock-style",
		"@@example":                  "domain must contain a dot",
		"||example.com^$third-party": "adblock-style",
		"singlelabel":                "domain must contain a dot",
	}
	for line, wantErr := range invalid {
		_, err := CleanRules(line, 10)
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("CleanRules(%q) error = %v, want substring %q", line, err, wantErr)
		}
	}
}

func TestDecidePrecedence(t *testing.T) {
	cat := testCatalog(t)

	// Lists only. The compiled policy keeps the device's DNS provider choice.
	c := Compile("p1", "a1", 1, []string{"oisd-big", "hagezi-tif"}, "", ProviderPrivacy, cat)
	if c.DNSProvider != ProviderPrivacy {
		t.Errorf("compiled DNS provider = %q, want %q", c.DNSProvider, ProviderPrivacy)
	}
	cases := []struct {
		domain  string
		blocked bool
		matched string
	}{
		{"ads.example", true, "OISD Big"},
		{"sub.ads.example", true, "OISD Big"},
		{"ADS.EXAMPLE.", true, "OISD Big"},
		{"tracker.example", true, "OISD Big"},
		{"malware.example", true, "HaGeZi TIF Mini"},
		{"deep.sub.malware.example", true, "HaGeZi TIF Mini"},
		{"example", false, ""},
		{"notads.example", false, ""},
		{"ads.example.org", false, ""},
		{"example.com", false, ""},
	}
	for _, tc := range cases {
		blocked, matched := c.Decide(tc.domain)
		if blocked != tc.blocked || matched != tc.matched {
			t.Errorf("Decide(%q) = %v, %q; want %v, %q", tc.domain, blocked, matched, tc.blocked, tc.matched)
		}
	}
	// First enabled list in order wins when several match.
	both := Compile("p1", "a1", 1, []string{"hagezi-tif", "oisd-big"}, "", "", cat)
	if blocked, matched := both.Decide("malware.example"); !blocked || matched != "HaGeZi TIF Mini" {
		t.Errorf("first match should come from hagezi-tif, got %v %q", blocked, matched)
	}

	// Custom rules: allow overrides lists for the domain and its subdomains, and
	// the most specific rule wins when allow and block rules overlap.
	rules := `
@@||ads.example^
||allowed.example^
||tracker.example^
@@||deep.tracker.example^
`
	c2 := Compile("p1", "a1", 2, []string{"oisd-big", "hagezi-tif"}, rules, ProviderAutomatic, cat)
	rCases := []struct {
		domain  string
		blocked bool
		matched string
	}{
		{"ads.example", false, ""},
		{"sub.ads.example", false, ""},
		{"tracker.example", true, "Custom rule"}, // custom block shadows the list
		{"other.tracker.example", true, "Custom rule"},
		{"deep.tracker.example", false, ""}, // more specific allow wins
		{"x.deep.tracker.example", false, ""},
		{"allowed.example", true, "Custom rule"},
		{"x.allowed.example", true, "Custom rule"},
		{"malware.example", true, "HaGeZi TIF Mini"}, // untouched by custom rules
	}
	for _, tc := range rCases {
		blocked, matched := c2.Decide(tc.domain)
		if blocked != tc.blocked || matched != tc.matched {
			t.Errorf("custom Decide(%q) = %v, %q; want %v, %q", tc.domain, blocked, matched, tc.blocked, tc.matched)
		}
	}

	// Equal-length rules: allow wins ties regardless of order.
	tie := Compile("p1", "a1", 3, nil, "||tie.example^\n@@||tie.example^\n||tie2.example^\n||tie2.example^", "", cat)
	if blocked, _ := tie.Decide("tie.example"); blocked {
		t.Error("allow must win a same-domain tie")
	}
	if blocked, matched := tie.Decide("tie2.example"); !blocked || matched != "Custom rule" {
		t.Errorf("duplicate block rules: %v %q", blocked, matched)
	}

	// More specific block beats broader allow.
	spec := Compile("p1", "a1", 4, nil, "@@||example.com^\n||ads.example.com^", "", cat)
	if blocked, _ := spec.Decide("www.example.com"); blocked {
		t.Error("www.example.com should be allowed")
	}
	if blocked, matched := spec.Decide("ads.example.com"); !blocked || matched != "Custom rule" {
		t.Error("ads.example.com should be blocked by the more specific rule")
	}

	// A stored rule text that fails to parse must not disable list filtering.
	broken := Compile("p1", "a1", 5, []string{"oisd-big"}, "this is not a rule", "", cat)
	if blocked, matched := broken.Decide("ads.example"); !blocked || matched != "OISD Big" {
		t.Errorf("broken stored rules should be ignored, got %v %q", blocked, matched)
	}
	// Unknown list ids are ignored.
	unk := Compile("p1", "a1", 6, []string{"does-not-exist"}, "", "", cat)
	if blocked, _ := unk.Decide("ads.example"); blocked {
		t.Error("unknown list id must not block")
	}
	if unk.ProfileID != "p1" || unk.AccountID != "a1" || unk.Version != 6 {
		t.Errorf("compiled metadata = %+v", unk)
	}
	// An empty provider is normalized to automatic, and ids are case-folded.
	if unk.DNSProvider != ProviderAutomatic {
		t.Errorf("empty provider normalized to %q, want %q", unk.DNSProvider, ProviderAutomatic)
	}
	mixed := Compile("p1", "a1", 7, nil, "", "  Security ", cat)
	if mixed.DNSProvider != ProviderSecurity {
		t.Errorf("provider normalization = %q, want %q", mixed.DNSProvider, ProviderSecurity)
	}
}

func TestDNSProviderDefinitions(t *testing.T) {
	want := []struct{ id, label string }{
		{ProviderAutomatic, "Automatic"},
		{ProviderPrivacy, "Privacy Focus"},
		{ProviderSecurity, "Security Focus"},
		{ProviderPerformance, "Performance Focus"},
		{ProviderFiltering, "Filtering Focus"},
	}
	if len(dnsProviders) != len(want) {
		t.Fatalf("dnsProviders = %+v", dnsProviders)
	}
	for i, w := range want {
		p := dnsProviders[i]
		if p.ID != w.id || p.Label != w.label {
			t.Errorf("dnsProviders[%d] = %+v, want id=%q label=%q", i, p, w.id, w.label)
		}
		if p.Description == "" {
			t.Errorf("dnsProviders[%d] has no description", i)
		}
		if !ValidDNSProvider(p.ID) {
			t.Errorf("ValidDNSProvider(%q) = false", p.ID)
		}
	}
	if ValidDNSProvider("") || ValidDNSProvider("bogus") || ValidDNSProvider("Automatic") {
		t.Error("invalid provider ids accepted")
	}
}

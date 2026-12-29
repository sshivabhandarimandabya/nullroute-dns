// Package policy defines presets, extra protection modules, DNS provider
// options, custom rule parsing, and the per-query decision engine.
package policy

import (
	"fmt"
	"strings"

	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/providers"
)

const (
	PresetStandard = "standard"
	PresetFamily   = "family"
	PresetStrict   = "strict"
	PresetCustom   = "custom"
)

// ModuleCategories maps each dashboard protection module to the list category
// whose lists it enables.
var ModuleCategories = map[string]string{
	"adult-content": "adult",
	"gambling":      "gambling",
	"social-apps":   "social",
}

type Preset struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	ListIDs     []string `json:"list_ids"`
}

type Module struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	ListIDs     []string `json:"list_ids"`
}

// DNS provider ids. A device profile stores one of these in dns_provider and
// the DNS engine routes its allowed queries through the matching upstream
// pool; automatic (and any unset or unknown id) uses the default pool.
const (
	ProviderAutomatic   = providers.Automatic
	ProviderPrivacy     = providers.Privacy
	ProviderSecurity    = providers.Security
	ProviderPerformance = providers.Performance
	ProviderFiltering   = providers.Filtering
)

type DNSProvider struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// Pool is filled in by the API for each deployment: "default" (queries use
	// UPSTREAM_DNS), "dedicated" (a provider pool is configured and serving),
	// or "fallback" (the provider pool failed recently and queries use the
	// default pool until it is retried).
	Pool string `json:"pool"`
	// Resolvers lists the host names or addresses of the upstreams that
	// queries for this provider use right now. The API fills it for signed-in
	// accounts only.
	Resolvers []string `json:"resolvers,omitempty"`
}

type Config struct {
	Presets             []Preset      `json:"presets"`
	Modules             []Module      `json:"modules"`
	DNSProviders        []DNSProvider `json:"dns_providers"`
	CustomRulesLimit    int           `json:"custom_rules_limit"`
	DeviceLimit         int           `json:"device_limit"`
	QueryRetentionHours int           `json:"query_retention_hours"`
}

// dnsProviders are the per-profile resolver pool choices. Each named provider
// maps to its own upstream pool in the DNS engine; when that pool is not
// configured or does not answer, queries fall back to the default pool
// (UPSTREAM_DNS).
var dnsProviders = []DNSProvider{
	{ID: ProviderAutomatic, Label: "Automatic", Description: "Uses this server's default upstream pool (UPSTREAM_DNS)."},
	{ID: ProviderPrivacy, Label: "Privacy Focus", Description: "Privacy-focused resolver pool for allowed queries."},
	{ID: ProviderSecurity, Label: "Security Focus", Description: "Threat-blocking resolver pool. Upstream filters still apply to allowed domains."},
	{ID: ProviderPerformance, Label: "Performance Focus", Description: "Low-latency resolver pool for allowed queries."},
	{ID: ProviderFiltering, Label: "Filtering Focus", Description: "Family-filtering resolver pool. Upstream filters still apply to allowed domains."},
}

// BuildConfig builds the dashboard policy configuration for a list catalog.
// Presets are derived from catalog metadata so daily list updates propagate
// without a server release: Standard is the flagged defaults, Family adds
// DNS-native ads/privacy/malware lists, Strict enables every list.
func BuildConfig(cat *lists.Catalog, customRulesLimit, deviceLimit, retentionHours int) Config {
	all := cat.AllIDs()
	standard := cat.DefaultIDs()
	family := union(standard, cat.IDsByCategory(true, "ads", "privacy", "malware"))
	strict := append([]string(nil), all...)

	modules := []Module{
		{ID: "adult-content", Label: "Adult content", Description: "Pornography and explicit domains.", ListIDs: nonNil(cat.IDsByCategory(false, "adult"))},
		{ID: "gambling", Label: "Gambling", Description: "Betting, casinos, and related domains.", ListIDs: nonNil(cat.IDsByCategory(false, "gambling"))},
		{ID: "social-apps", Label: "Social apps", Description: "Social networks and similar apps.", ListIDs: nonNil(cat.IDsByCategory(false, "social"))},
	}
	return Config{
		Presets: []Preset{
			{ID: PresetStandard, Label: "Standard", Description: "Balanced protection for daily browsing.", ListIDs: nonNil(standard)},
			{ID: PresetFamily, Label: "Family", Description: "Safer defaults for shared devices.", ListIDs: nonNil(family)},
			{ID: PresetStrict, Label: "Strict", Description: "Maximum filtering. More sites may break.", ListIDs: nonNil(strict)},
		},
		Modules:             modules,
		DNSProviders:        dnsProviders,
		CustomRulesLimit:    customRulesLimit,
		DeviceLimit:         deviceLimit,
		QueryRetentionHours: retentionHours,
	}
}

// ValidDNSProvider reports whether id is a known provider id.
func ValidDNSProvider(id string) bool {
	for _, p := range dnsProviders {
		if p.ID == id {
			return true
		}
	}
	return false
}

// ValidPreset reports whether id is a known preset id (including custom).
func ValidPreset(id string) bool {
	switch id {
	case PresetStandard, PresetFamily, PresetStrict, PresetCustom:
		return true
	}
	return false
}

// NormalizeModules keeps only known module ids and drops false values.
func NormalizeModules(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(ModuleCategories))
	for id := range ModuleCategories {
		out[id] = in[id]
	}
	return out
}

// EffectiveListIDs returns the union of explicitly selected lists and lists
// pulled in by enabled protection modules, preserving catalog order.
func EffectiveListIDs(cat *lists.Catalog, selected []string, modules map[string]bool) []string {
	want := make(map[string]bool, len(selected)+3)
	for _, id := range selected {
		if cat.Has(id) {
			want[id] = true
		}
	}
	for moduleID, enabled := range modules {
		if !enabled {
			continue
		}
		if catID, ok := ModuleCategories[moduleID]; ok {
			for _, id := range cat.IDsByCategory(false, catID) {
				want[id] = true
			}
		}
	}
	var out []string
	for _, id := range cat.AllIDs() {
		if want[id] {
			out = append(out, id)
		}
	}
	return out
}

func union(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	var out []string
	for _, s := range append(append([]string(nil), a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Rule is one custom allow or block entry.
type Rule struct {
	Domain string `json:"domain"`
	Allow  bool   `json:"allow"`
}

// NormalizeDomain lowercases, strips a wildcard prefix, and validates a domain.
func NormalizeDomain(input string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(input))
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimSuffix(d, ".")
	if d == "" || len(d) > 253 {
		return "", fmt.Errorf("invalid domain")
	}
	if strings.ContainsAny(d, " \t\r\n/\\:@") {
		return "", fmt.Errorf("invalid domain")
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("domain must contain a dot")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", fmt.Errorf("invalid domain label")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("invalid domain label")
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
				return "", fmt.Errorf("invalid domain")
			}
		}
	}
	return d, nil
}

// ParseRuleLine parses one custom rule. Accepted forms are a bare domain,
// ||domain^ (block), and @@||domain^ (allow).
func ParseRuleLine(line string) (Rule, error) {
	s := strings.TrimSpace(line)
	if s == "" {
		return Rule{}, fmt.Errorf("empty rule")
	}
	if len(s) > 300 {
		return Rule{}, fmt.Errorf("rule is too long")
	}
	allow := false
	if strings.HasPrefix(s, "@@") {
		allow = true
		s = strings.TrimSpace(strings.TrimPrefix(s, "@@"))
	}
	if strings.HasPrefix(s, "||") || strings.HasSuffix(s, "^") {
		if !strings.HasPrefix(s, "||") || !strings.HasSuffix(s, "^") {
			return Rule{}, fmt.Errorf("adblock-style rules must look like ||example.com^ or @@||example.com^")
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "||"), "^"))
	}
	d, err := NormalizeDomain(s)
	if err != nil {
		return Rule{}, err
	}
	return Rule{Domain: d, Allow: allow}, nil
}

// ParseRules parses multi-line custom rules text and returns normalized rules.
func ParseRules(text string) ([]Rule, error) {
	var out []Rule
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		rule, err := ParseRuleLine(trimmed)
		if err != nil {
			return nil, fmt.Errorf("rule on line %d: %v", i+1, err)
		}
		out = append(out, rule)
	}
	return out, nil
}

// CleanRules validates rules text and returns its canonical representation.
func CleanRules(text string, limit int) (string, error) {
	rules, err := ParseRules(text)
	if err != nil {
		return "", err
	}
	if limit > 0 && len(rules) > limit {
		return "", fmt.Errorf("too many custom rules (limit %d)", limit)
	}
	lines := make([]string, 0, len(rules))
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		key := "b:" + r.Domain
		line := "||" + r.Domain + "^"
		if r.Allow {
			key = "a:" + r.Domain
			line = "@@||" + r.Domain + "^"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// Compiled is an immutable, query-ready snapshot of one profile's policy.
type Compiled struct {
	ProfileID   string
	AccountID   string
	Version     int64
	DNSProvider string
	Lists       []ListRef
	Rules       []Rule
	catalog     *lists.Catalog
}

type ListRef struct {
	ID   string
	Name string
}

// Compile builds a Compiled policy for a profile. An empty dnsProvider is
// normalized to ProviderAutomatic so the engine always has a value to route.
func Compile(profileID, accountID string, version int64, listIDs []string, rulesText, dnsProvider string, cat *lists.Catalog) *Compiled {
	provider := strings.ToLower(strings.TrimSpace(dnsProvider))
	if provider == "" {
		provider = ProviderAutomatic
	}
	c := &Compiled{ProfileID: profileID, AccountID: accountID, Version: version, DNSProvider: provider, catalog: cat}
	seen := make(map[string]bool, len(listIDs))
	for _, id := range listIDs {
		if seen[id] || !cat.Has(id) {
			continue
		}
		seen[id] = true
		c.Lists = append(c.Lists, ListRef{ID: id, Name: cat.Name(id)})
	}
	// Rules are stored in canonical form; ignore parse errors on read so a
	// single bad row cannot take DNS down.
	rules, err := ParseRules(rulesText)
	if err == nil {
		c.Rules = rules
	}
	return c
}

// Decide evaluates a domain. Precedence: the most specific custom rule wins
// (allow wins ties), then the first enabled filter list that matches.
// matched is the list display name or "Custom rule"; it is empty when allowed.
func (c *Compiled) Decide(domain string) (blocked bool, matched string) {
	d := strings.TrimSuffix(strings.ToLower(domain), ".")
	bestLen := -1
	allow := false
	ruleHit := false
	for _, r := range c.Rules {
		if d != r.Domain && !strings.HasSuffix(d, "."+r.Domain) {
			continue
		}
		if len(r.Domain) > bestLen || (len(r.Domain) == bestLen && r.Allow && !allow) {
			bestLen = len(r.Domain)
			allow = r.Allow
			ruleHit = true
		}
	}
	if ruleHit {
		if allow {
			return false, ""
		}
		return true, "Custom rule"
	}
	for _, l := range c.Lists {
		if c.catalog.Match(l.ID, d) {
			return true, l.Name
		}
	}
	return false, ""
}

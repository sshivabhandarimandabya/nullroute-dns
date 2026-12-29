// Package lists loads normalized filter lists produced by lists/build_lists.py.
//
// Each list is stored as a sorted, newline-separated domain file plus a
// manifest.json that describes the catalog. Lookups use binary search over the
// domain and each parent suffix, so memory stays close to the text size.
package lists

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ListMeta describes one filter list in the public catalog.
type ListMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Audience    string `json:"audience"`
	SourceType  string `json:"source_type"`
	ProjectURL  string `json:"project_url"`
	License     string `json:"license,omitempty"`
	Warning     string `json:"warning,omitempty"`
	Default     bool   `json:"default,omitempty"`
	File        string `json:"file,omitempty"`
	Domains     int    `json:"domains"`
	Checksum    string `json:"sha256,omitempty"`
}

// Manifest is the on-disk catalog written by the aggregator.
type Manifest struct {
	Version   int        `json:"version"`
	UpdatedAt string     `json:"updated_at"`
	Lists     []ListMeta `json:"lists"`
}

type listData struct {
	meta    ListMeta
	domains []string // sorted, unique
	set     map[string]struct{}
}

// Catalog is an immutable snapshot of the loaded lists.
type Catalog struct {
	manifest  Manifest
	updatedAt time.Time
	order     []string
	byID      map[string]*listData
}

// Store holds the current catalog and reloads it when manifest.json changes.
type Store struct {
	dir     string
	current atomic.Pointer[Catalog]
	mu      sync.Mutex
	modTime time.Time
	size    int64
}

// Open loads the catalog from dir. It fails when manifest.json is missing so
// operators notice an unbuilt list directory immediately.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Snapshot returns the active catalog.
func (s *Store) Snapshot() *Catalog {
	return s.current.Load()
}

// Dir returns the directory the store loads from.
func (s *Store) Dir() string { return s.dir }

// Reload reparses manifest.json and all referenced domain files.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	manifestPath := filepath.Join(s.dir, "manifest.json")
	info, err := os.Stat(manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest %s: %w (run lists/build_lists.py or use --seed)", manifestPath, err)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("parse manifest: %w", err)
	}
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported manifest version %d", manifest.Version)
	}
	if len(manifest.Lists) == 0 {
		return errors.New("manifest contains no lists")
	}
	cat := &Catalog{
		manifest: manifest,
		order:    make([]string, 0, len(manifest.Lists)),
		byID:     make(map[string]*listData, len(manifest.Lists)),
	}
	if t, err := time.Parse(time.RFC3339, manifest.UpdatedAt); err == nil {
		cat.updatedAt = t
	}
	for _, meta := range manifest.Lists {
		if meta.ID == "" {
			return errors.New("manifest list is missing id")
		}
		if _, dup := cat.byID[meta.ID]; dup {
			return fmt.Errorf("duplicate list id %q in manifest", meta.ID)
		}
		file := meta.File
		if file == "" {
			file = meta.ID + ".domains"
		}
		if filepath.IsAbs(file) || strings.Contains(file, "..") {
			return fmt.Errorf("invalid list file %q", file)
		}
		domains, err := readDomains(filepath.Join(s.dir, file))
		if err != nil {
			if os.IsNotExist(err) {
				// A list in the catalog without a downloaded file simply has no
				// domains; this keeps partial builds usable.
				domains = nil
			} else {
				return fmt.Errorf("read list %s: %w", meta.ID, err)
			}
		}
		meta.File = file
		meta.Domains = len(domains)
		data := &listData{meta: meta, domains: domains}
		cat.byID[meta.ID] = data
		cat.order = append(cat.order, meta.ID)
	}
	s.current.Store(cat)
	s.modTime = info.ModTime()
	s.size = info.Size()
	return nil
}

// ReloadIfChanged reloads when manifest.json was replaced or rewritten.
func (s *Store) ReloadIfChanged() (bool, error) {
	info, err := os.Stat(filepath.Join(s.dir, "manifest.json"))
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	unchanged := info.ModTime().Equal(s.modTime) && info.Size() == s.size
	s.mu.Unlock()
	if unchanged {
		return false, nil
	}
	if err := s.Reload(); err != nil {
		return false, err
	}
	return true, nil
}

func readDomains(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []string{}, nil
	}
	lines := strings.Split(string(raw), "\n")
	out := make([]string, 0, len(lines))
	sorted := true
	for _, line := range lines {
		d := strings.TrimSpace(line)
		if d == "" {
			continue
		}
		if len(out) > 0 && d <= out[len(out)-1] {
			sorted = false
		}
		out = append(out, d)
	}
	if !sorted {
		sort.Strings(out)
	}
	// Compact in place when duplicates slipped through.
	if len(out) > 1 {
		n := 0
		for _, d := range out {
			if n == 0 || out[n-1] != d {
				out[n] = d
				n++
			}
		}
		out = out[:n]
	}
	return out, nil
}

// Lists returns catalog metadata ordered as in the manifest.
func (c *Catalog) Lists() []ListMeta {
	out := make([]ListMeta, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.byID[id].meta)
	}
	return out
}

// UpdatedAt returns the manifest update time.
func (c *Catalog) UpdatedAt() time.Time { return c.updatedAt }

// Has reports whether a list id exists in the catalog.
func (c *Catalog) Has(id string) bool {
	_, ok := c.byID[id]
	return ok
}

// Name returns the display name for a list id.
func (c *Catalog) Name(id string) string {
	if d, ok := c.byID[id]; ok {
		return d.meta.Name
	}
	return id
}

// DefaultIDs returns ids of lists flagged as default (the Standard preset).
func (c *Catalog) DefaultIDs() []string {
	var out []string
	for _, id := range c.order {
		if c.byID[id].meta.Default {
			out = append(out, id)
		}
	}
	return out
}

// AllIDs returns every list id in manifest order.
func (c *Catalog) AllIDs() []string {
	return append([]string(nil), c.order...)
}

// IDsByCategory returns list ids whose category matches one of cats,
// optionally skipping lists marked for advanced/browser-extension use.
func (c *Catalog) IDsByCategory(skipAdvanced bool, cats ...string) []string {
	want := make(map[string]struct{}, len(cats))
	for _, cat := range cats {
		want[cat] = struct{}{}
	}
	var out []string
	for _, id := range c.order {
		m := c.byID[id].meta
		if skipAdvanced && (m.Audience == "advanced" || m.SourceType == "browser-extension") {
			continue
		}
		if _, ok := want[m.Category]; ok {
			out = append(out, id)
		}
	}
	return out
}

// Match reports whether domain or any parent suffix is present in listID.
// Entries match subdomains: "example.com" blocks "a.b.example.com".
func (c *Catalog) Match(listID, domain string) bool {
	d, ok := c.byID[listID]
	if !ok || len(d.domains) == 0 {
		return false
	}
	if d.set == nil {
		// Hot path avoids building a map for every list on startup; binary
		// search over sorted slices is fast and memory-light.
	}
	name := strings.TrimSuffix(strings.ToLower(domain), ".")
	for {
		if containsSorted(d.domains, name) {
			return true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[i+1:]
		if !strings.Contains(name, ".") {
			// Do not match bare TLDs; list entries always have a dot.
			return false
		}
	}
}

func containsSorted(sorted []string, target string) bool {
	i := sort.SearchStrings(sorted, target)
	return i < len(sorted) && sorted[i] == target
}

// TotalDomains returns the summed domain count across all lists.
func (c *Catalog) TotalDomains() int {
	n := 0
	for _, id := range c.order {
		n += len(c.byID[id].domains)
	}
	return n
}

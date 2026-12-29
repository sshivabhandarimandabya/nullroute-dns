package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Scope selects either every device of an account (DeviceID == "") or one device.
type Scope struct {
	AccountID string
	DeviceID  string
}

// QueryEntry is one DNS query log row, shared by REST, SSE, and the logger.
type QueryEntry struct {
	ID          int64   `json:"id"`
	EventID     string  `json:"event_id,omitempty"`
	ProfileID   string  `json:"profile_id"`
	DeviceID    string  `json:"device_id"`
	Domain      string  `json:"domain"`
	QueryType   string  `json:"query_type"`
	Action      string  `json:"action"`
	MatchedList string  `json:"matched_list"`
	LatencyMs   float64 `json:"latency_ms"`
	RCode       int     `json:"rcode"`
	Timestamp   int64   `json:"timestamp"`
	TsNs        int64   `json:"ts_ns"`
}

// LogRecord is the input for the async logger. AccountID is not sent to clients.
type LogRecord struct {
	QueryEntry
	AccountID string
	TsNs      int64
}

type QueryFilter struct {
	Limit  int
	Cursor int64
	Since  int64
	Search string
	Action string
}

type QueryPage struct {
	Entries    []QueryEntry `json:"entries"`
	NextCursor string       `json:"next_cursor"`
}

// InsertLogs writes a batch of query logs and updates daily aggregates in one
// transaction. It fills ID and EventID on each entry.
func (s *Store) InsertLogs(entries []LogRecord) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`INSERT INTO query_logs (profile_id, account_id, domain, query_type, action, matched_list, latency_ms, rcode, ts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	type dayAgg struct{ total, blocked int64 }
	byDay := make(map[string]*dayAgg)
	for i := range entries {
		e := &entries[i]
		res, err := stmt.Exec(e.ProfileID, e.AccountID, e.Domain, e.QueryType, e.Action, e.MatchedList, e.LatencyMs, e.RCode, e.Timestamp)
		if err != nil {
			return err
		}
		if id, err := res.LastInsertId(); err == nil {
			e.ID = id
			// Use the same stable event id for live SSE events and REST history
			// so clients can deduplicate entries across reconnects and reloads.
			e.EventID = fmt.Sprintf("db-%d", id)
		}
		e.DeviceID = e.ProfileID
		if e.TsNs == 0 {
			e.TsNs = e.Timestamp * 1_000_000_000
		}
		day := time.Unix(e.Timestamp, 0).UTC().Format("2006-01-02")
		agg := byDay[day]
		if agg == nil {
			agg = &dayAgg{}
			byDay[day] = agg
		}
		agg.total++
		if e.Action == "blocked" {
			agg.blocked++
		}
	}
	for day, agg := range byDay {
		if _, err := tx.Exec(`INSERT INTO daily_stats (day, total, blocked) VALUES (?, ?, ?)
			ON CONFLICT(day) DO UPDATE SET total = total + excluded.total, blocked = blocked + excluded.blocked`,
			day, agg.total, agg.blocked); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func scopeWhere(scope Scope, conds ...string) (string, []any) {
	parts := []string{"account_id = ?"}
	args := []any{scope.AccountID}
	if scope.DeviceID != "" {
		parts = append(parts, "profile_id = ?")
		args = append(args, scope.DeviceID)
	}
	parts = append(parts, conds...)
	return strings.Join(parts, " AND "), args
}

// ListQueries returns newest-first entries with cursor pagination.
func (s *Store) ListQueries(scope Scope, f QueryFilter, now int64) (QueryPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var conds []string
	args := []any{scope.AccountID}
	if scope.DeviceID != "" {
		conds = append(conds, "profile_id = ?")
		args = append(args, scope.DeviceID)
	}
	if f.Since > 0 {
		conds = append(conds, "ts >= ?")
		args = append(args, f.Since)
	}
	if f.Action == "blocked" || f.Action == "allowed" {
		conds = append(conds, "action = ?")
		args = append(args, f.Action)
	}
	if f.Search = strings.TrimSpace(f.Search); f.Search != "" {
		conds = append(conds, "domain LIKE ? ESCAPE '\\'")
		args = append(args, "%"+escapeLike(strings.ToLower(f.Search))+"%")
	}
	if f.Cursor > 0 {
		conds = append(conds, "id < ?")
		args = append(args, f.Cursor)
	}
	where := "account_id = ?"
	if len(conds) > 0 {
		where += " AND " + strings.Join(conds, " AND ")
	}
	args = append(args, limit+1)
	rows, err := s.db.Query(`SELECT id, profile_id, domain, query_type, action, matched_list, latency_ms, rcode, ts FROM query_logs WHERE `+where+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return QueryPage{}, err
	}
	defer rows.Close()
	page := QueryPage{Entries: []QueryEntry{}}
	for rows.Next() {
		var e QueryEntry
		if err := rows.Scan(&e.ID, &e.ProfileID, &e.Domain, &e.QueryType, &e.Action, &e.MatchedList, &e.LatencyMs, &e.RCode, &e.Timestamp); err != nil {
			return QueryPage{}, err
		}
		e.DeviceID = e.ProfileID
		e.TsNs = e.Timestamp * 1_000_000_000
		e.EventID = fmt.Sprintf("db-%d", e.ID)
		page.Entries = append(page.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return QueryPage{}, err
	}
	if len(page.Entries) > limit {
		last := page.Entries[limit-1]
		page.Entries = page.Entries[:limit]
		page.NextCursor = strconv.FormatInt(last.ID, 10)
	}
	return page, nil
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// ── Stats ───────────────────────────────────────────────────────────────────

type Bucket struct {
	Ts      int64 `json:"ts"`
	Total   int64 `json:"total"`
	Blocked int64 `json:"blocked"`
}

type TopDomain struct {
	Domain string `json:"domain"`
	Count  int64  `json:"count"`
	Hourly []int  `json:"hourly"`
}

type Stats struct {
	Window         string         `json:"window"`
	WindowHours    int            `json:"window_hours"`
	TotalQueries   int64          `json:"total_queries"`
	BlockedCount   int64          `json:"blocked_count"`
	AllowedCount   int64          `json:"allowed_count"`
	BlockRate      float64        `json:"block_rate"`
	BlockSources   map[string]int `json:"block_sources"`
	QueryTypes     map[string]int `json:"query_types"`
	QueriesOverTime []Bucket      `json:"queries_over_time"`
	TopBlocked     []TopDomain    `json:"top_blocked"`
	TopAllowed     []TopDomain    `json:"top_allowed"`
}

const statsBuckets = 24

// ParseWindowHours parses "1h", "6h", "24h" and clamps to [1, maxHours].
func ParseWindowHours(window string, maxHours int) int {
	w := strings.ToLower(strings.TrimSpace(window))
	w = strings.TrimSuffix(w, "h")
	n, err := strconv.Atoi(w)
	if err != nil || n < 1 {
		n = 24
	}
	if maxHours < 1 {
		maxHours = 24
	}
	if n > maxHours {
		n = maxHours
	}
	return n
}

// Stats computes dashboard statistics over the retained window.
func (s *Store) Stats(scope Scope, window string, maxHours int, now int64) (Stats, error) {
	hours := ParseWindowHours(window, maxHours)
	start := now - int64(hours*3600)
	bucketSec := int64(hours*3600) / statsBuckets
	if bucketSec < 1 {
		bucketSec = 1
	}
	st := Stats{
		Window:          fmt.Sprintf("%dh", hours),
		WindowHours:     hours,
		BlockSources:    map[string]int{},
		QueryTypes:      map[string]int{},
		QueriesOverTime: make([]Bucket, statsBuckets),
		TopBlocked:      []TopDomain{},
		TopAllowed:      []TopDomain{},
	}
	for i := range st.QueriesOverTime {
		st.QueriesOverTime[i] = Bucket{Ts: start + int64(i)*bucketSec + bucketSec/2}
	}

	baseWhere, baseArgs := scopeWhere(scope, "ts >= ?")
	baseArgs = append(append([]any(nil), baseArgs...), start)

	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0) FROM query_logs WHERE `+baseWhere, baseArgs...).
		Scan(&st.TotalQueries, &st.BlockedCount); err != nil {
		return Stats{}, err
	}
	st.AllowedCount = st.TotalQueries - st.BlockedCount
	if st.TotalQueries > 0 {
		st.BlockRate = math.Round(float64(st.BlockedCount)/float64(st.TotalQueries)*1000) / 10
	}

	if err := s.queryCountMap(`SELECT query_type, COUNT(*) FROM query_logs WHERE `+baseWhere+` GROUP BY query_type`, baseArgs, st.QueryTypes); err != nil {
		return Stats{}, err
	}
	if err := s.queryCountMap(`SELECT matched_list, COUNT(*) FROM query_logs WHERE `+baseWhere+` AND action = 'blocked' AND matched_list <> '' GROUP BY matched_list`, baseArgs, st.BlockSources); err != nil {
		return Stats{}, err
	}

	// Time series buckets. Placeholder order: SELECT expression first, then WHERE.
	seriesWhere, seriesArgs := scopeWhere(scope, "ts >= ?")
	seriesArgs = append(seriesArgs, start)
	seriesArgs = append([]any{start, bucketSec}, seriesArgs...)
	rows, err := s.db.Query(`SELECT CAST((ts - ?) / ? AS INTEGER) AS b, COUNT(*), COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0)
		FROM query_logs WHERE `+seriesWhere+` GROUP BY b`, seriesArgs...)
	if err != nil {
		return Stats{}, err
	}
	for rows.Next() {
		var b int
		var total, blocked int64
		if err := rows.Scan(&b, &total, &blocked); err != nil {
			rows.Close()
			return Stats{}, err
		}
		if b < 0 {
			b = 0
		}
		if b >= statsBuckets {
			b = statsBuckets - 1
		}
		st.QueriesOverTime[b].Total += total
		st.QueriesOverTime[b].Blocked += blocked
	}
	if err := rows.Close(); err != nil {
		return Stats{}, err
	}

	topBlocked, err := s.topDomains(scope, "blocked", start, bucketSec, now)
	if err != nil {
		return Stats{}, err
	}
	topAllowed, err := s.topDomains(scope, "allowed", start, bucketSec, now)
	if err != nil {
		return Stats{}, err
	}
	st.TopBlocked = topBlocked
	st.TopAllowed = topAllowed
	return st, nil
}

func (s *Store) queryCountMap(q string, args []any, out map[string]int) error {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key sql.NullString
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return err
		}
		k := key.String
		if k == "" {
			k = "—"
		}
		out[k] = n
	}
	return rows.Err()
}

func (s *Store) topDomains(scope Scope, action string, start, bucketSec, now int64) ([]TopDomain, error) {
	where, args := scopeWhere(scope, "action = ?", "ts >= ?")
	args = append(args, action, start)
	rows, err := s.db.Query(`SELECT domain, COUNT(*) AS c FROM query_logs WHERE `+where+` GROUP BY domain ORDER BY c DESC, domain ASC LIMIT 5`, args...)
	if err != nil {
		return nil, err
	}
	out := []TopDomain{}
	idx := map[string]int{}
	for rows.Next() {
		var t TopDomain
		if err := rows.Scan(&t.Domain, &t.Count); err != nil {
			rows.Close()
			return nil, err
		}
		t.Hourly = make([]int, statsBuckets)
		idx[t.Domain] = len(out)
		out = append(out, t)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(out)), ",")
	// Placeholder order: SELECT expression (start, bucketSec), scope, action, start, domains.
	w, a := scopeWhere(scope, "action = ?", "ts >= ?", "domain IN ("+placeholders+")")
	argsH := append([]any{start, bucketSec}, a...)
	argsH = append(argsH, action, start)
	for _, t := range out {
		argsH = append(argsH, t.Domain)
	}
	hrows, err := s.db.Query(`SELECT domain, CAST((ts - ?) / ? AS INTEGER) AS b, COUNT(*) FROM query_logs WHERE `+w+` GROUP BY domain, b`, argsH...)
	if err != nil {
		return nil, err
	}
	defer hrows.Close()
	for hrows.Next() {
		var domain string
		var b int
		var n int
		if err := hrows.Scan(&domain, &b, &n); err != nil {
			return nil, err
		}
		i, ok := idx[domain]
		if !ok {
			continue
		}
		if b < 0 {
			b = 0
		}
		if b >= statsBuckets {
			b = statsBuckets - 1
		}
		out[i].Hourly[b] += n
	}
	return out, hrows.Err()
}

type DeviceCount struct {
	DeviceID string `json:"device_id"`
	Count    int64  `json:"count"`
}

type DomainStats struct {
	Domain       string         `json:"domain"`
	WindowHours  int            `json:"window_hours"`
	TotalQueries int64          `json:"total_queries"`
	BlockedCount int64          `json:"blocked_count"`
	AllowedCount int64          `json:"allowed_count"`
	BlockRate    float64        `json:"block_rate"`
	Action       string         `json:"action"`
	QueryTypes   map[string]int `json:"query_types"`
	Sources      map[string]int `json:"sources"`
	LatencyAvgMs float64        `json:"latency_avg_ms"`
	FirstSeen    int64          `json:"first_seen"`
	LastSeen     int64          `json:"last_seen"`
	Devices      []DeviceCount  `json:"devices"`
}

// DomainStats returns per-domain statistics for the detail modal.
func (s *Store) DomainStats(scope Scope, domain, window string, maxHours int, now int64) (DomainStats, error) {
	hours := ParseWindowHours(window, maxHours)
	start := now - int64(hours*3600)
	ds := DomainStats{
		Domain: domain, WindowHours: hours,
		QueryTypes: map[string]int{}, Sources: map[string]int{}, Devices: []DeviceCount{},
	}
	where, args := scopeWhere(scope, "domain = ?", "ts >= ?")
	args = append(args, domain, start)
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0),
		COALESCE(AVG(latency_ms), 0), COALESCE(MIN(ts), 0), COALESCE(MAX(ts), 0)
		FROM query_logs WHERE `+where, args...).
		Scan(&ds.TotalQueries, &ds.BlockedCount, &ds.LatencyAvgMs, &ds.FirstSeen, &ds.LastSeen); err != nil {
		return DomainStats{}, err
	}
	ds.AllowedCount = ds.TotalQueries - ds.BlockedCount
	if ds.TotalQueries > 0 {
		ds.BlockRate = math.Round(float64(ds.BlockedCount)/float64(ds.TotalQueries)*1000) / 10
	}
	ds.LatencyAvgMs = math.Round(ds.LatencyAvgMs*100) / 100
	switch {
	case ds.TotalQueries == 0:
		ds.Action = "none"
	case ds.AllowedCount == 0:
		ds.Action = "blocked"
	case ds.BlockedCount == 0:
		ds.Action = "allowed"
	default:
		ds.Action = "mixed"
	}
	if err := s.queryCountMap(`SELECT query_type, COUNT(*) FROM query_logs WHERE `+where+` GROUP BY query_type`, args, ds.QueryTypes); err != nil {
		return DomainStats{}, err
	}
	if err := s.queryCountMap(`SELECT CASE WHEN action = 'blocked' AND matched_list <> '' THEN matched_list ELSE '—' END, COUNT(*) FROM query_logs WHERE `+where+` GROUP BY 1`, args, ds.Sources); err != nil {
		return DomainStats{}, err
	}
	rows, err := s.db.Query(`SELECT profile_id, COUNT(*) FROM query_logs WHERE `+where+` GROUP BY profile_id ORDER BY COUNT(*) DESC`, args...)
	if err != nil {
		return DomainStats{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var d DeviceCount
		if err := rows.Scan(&d.DeviceID, &d.Count); err != nil {
			return DomainStats{}, err
		}
		ds.Devices = append(ds.Devices, d)
	}
	return ds, rows.Err()
}

type MapDomain struct {
	Domain       string `json:"domain"`
	Count        int64  `json:"count"`
	BlockedCount int64  `json:"blocked_count"`
	Action       string `json:"action"`
}

// DomainMap returns the most queried domains for the visual DNS map.
func (s *Store) DomainMap(scope Scope, maxHours int, now int64) ([]MapDomain, error) {
	start := now - int64(maxHours*3600)
	where, args := scopeWhere(scope, "ts >= ?")
	args = append(args, start)
	rows, err := s.db.Query(`SELECT domain, COUNT(*) AS c, COALESCE(SUM(CASE WHEN action = 'blocked' THEN 1 ELSE 0 END), 0) AS b
		FROM query_logs WHERE `+where+` GROUP BY domain ORDER BY c DESC, domain ASC LIMIT 48`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MapDomain{}
	for rows.Next() {
		var m MapDomain
		if err := rows.Scan(&m.Domain, &m.Count, &m.BlockedCount); err != nil {
			return nil, err
		}
		switch {
		case m.BlockedCount == 0:
			m.Action = "allowed"
		case m.BlockedCount == m.Count:
			m.Action = "blocked"
		default:
			m.Action = "mixed"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteQueries removes retained history for a scope and reports the row count.
func (s *Store) DeleteQueries(scope Scope) (int64, error) {
	where, args := scopeWhere(scope)
	res, err := s.db.Exec(`DELETE FROM query_logs WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ── Public proof ────────────────────────────────────────────────────────────

type Proof struct {
	BlockedQueries      int64  `json:"blocked_queries"`
	BlockedQueriesLabel string `json:"blocked_queries_label"`
	WindowDays          int    `json:"window_days"`
	TotalAccounts       int64  `json:"total_accounts"`
	ServiceHealthy      bool   `json:"service_healthy"`
	AnalyticsDelayed    bool   `json:"analytics_delayed"`
	GeneratedAt         int64  `json:"generated_at"`
}

// Proof returns aggregate, non-identifying service statistics for the landing page.
func (s *Store) Proof(windowDays int, now int64) (Proof, error) {
	if windowDays <= 0 {
		windowDays = 90
	}
	startDay := time.Unix(now-int64(windowDays-1)*86400, 0).UTC().Format("2006-01-02")
	var blocked, accounts int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(blocked), 0) FROM daily_stats WHERE day >= ?`, startDay).Scan(&blocked); err != nil {
		return Proof{}, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&accounts); err != nil {
		return Proof{}, err
	}
	return Proof{
		BlockedQueries:      blocked,
		BlockedQueriesLabel: humanCompact(blocked),
		WindowDays:          windowDays,
		TotalAccounts:       accounts,
		ServiceHealthy:      true,
		GeneratedAt:         now,
	}, nil
}

func humanCompact(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// ── Housekeeping ────────────────────────────────────────────────────────────

type CleanupResult struct {
	ExpiredQueries int64
	ExpiredSessions int64
	UnusedAccounts int64
}

// Cleanup removes expired query logs, expired sessions, old daily aggregates,
// and never-used accounts older than 30 days.
func (s *Store) Cleanup(now int64, retentionHours int) (CleanupResult, error) {
	var res CleanupResult
	if retentionHours < 1 {
		retentionHours = 24
	}
	cutoff := now - int64(retentionHours*3600)
	r, err := s.db.Exec(`DELETE FROM query_logs WHERE ts < ?`, cutoff)
	if err != nil {
		return res, err
	}
	res.ExpiredQueries, _ = r.RowsAffected()

	r, err = s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, now)
	if err != nil {
		return res, err
	}
	res.ExpiredSessions, _ = r.RowsAffected()

	oldDays := time.Unix(now-100*86400, 0).UTC().Format("2006-01-02")
	if _, err := s.db.Exec(`DELETE FROM daily_stats WHERE day < ?`, oldDays); err != nil {
		return res, err
	}

	unusedBefore := now - 30*86400
	r, err = s.db.Exec(`DELETE FROM accounts
		WHERE created_at < ?
		  AND last_seen_at = created_at
		  AND last_login_at = 0
		  AND NOT EXISTS (SELECT 1 FROM query_logs q WHERE q.account_id = accounts.id)
		  AND (SELECT COUNT(*) FROM devices d WHERE d.account_id = accounts.id AND (d.rules_version = 1 AND d.created_at = accounts.created_at)) = 1
		  AND (SELECT COUNT(*) FROM devices d2 WHERE d2.account_id = accounts.id) = 1`, unusedBefore)
	if err != nil {
		return res, err
	}
	res.UnusedAccounts, _ = r.RowsAffected()
	return res, nil
}

// DeleteAccountQueries is a convenience wrapper used by tests.
func (s *Store) DeleteAccountQueries(accountID string) (int64, error) {
	return s.DeleteQueries(Scope{AccountID: accountID})
}

var _ = errors.Is

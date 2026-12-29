// Package store is the SQLite persistence layer for NullRoute DNS: accounts,
// sessions, devices (profiles), query logs, and aggregate counters.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrDeviceLimit = errors.New("device limit reached")
	ErrLastDevice  = errors.New("cannot delete the last device")
)

type Store struct {
	db *sql.DB
}

// Open opens (and creates if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One connection serializes writes and avoids SQLITE_BUSY. The DNS hot path
	// uses in-memory policy snapshots and an async logger, so it never waits on
	// this connection.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle for health checks and tests.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS accounts (
  id TEXT PRIMARY KEY,
  key_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  last_login_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_account ON sessions(account_id);
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT 'desktop',
  created_at INTEGER NOT NULL,
  lists TEXT NOT NULL DEFAULT '[]',
  custom_rules TEXT NOT NULL DEFAULT '',
  dns_provider TEXT NOT NULL DEFAULT 'automatic',
  preset_id TEXT NOT NULL DEFAULT 'custom',
  policy_modules TEXT NOT NULL DEFAULT '{}',
  rules_version INTEGER NOT NULL DEFAULT 1,
  rules_updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_devices_account ON devices(account_id);
CREATE TABLE IF NOT EXISTS query_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  domain TEXT NOT NULL,
  query_type TEXT NOT NULL,
  action TEXT NOT NULL,
  matched_list TEXT NOT NULL DEFAULT '',
  latency_ms REAL NOT NULL DEFAULT 0,
  rcode INTEGER NOT NULL DEFAULT 0,
  ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ql_profile_ts ON query_logs(profile_id, ts);
CREATE INDEX IF NOT EXISTS idx_ql_account_ts ON query_logs(account_id, ts);
CREATE INDEX IF NOT EXISTS idx_ql_profile_domain ON query_logs(profile_id, domain, ts);
CREATE TABLE IF NOT EXISTS daily_stats (
  day TEXT PRIMARY KEY,
  total INTEGER NOT NULL DEFAULT 0,
  blocked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value INTEGER NOT NULL
);`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	return nil
}

type Account struct {
	ID          string
	KeyHash     string
	CreatedAt   int64
	LastSeenAt  int64
	LastLoginAt int64
}

func (s *Store) CreateAccount(id, keyHash string, now int64) (Account, error) {
	a := Account{ID: id, KeyHash: keyHash, CreatedAt: now, LastSeenAt: now}
	_, err := s.db.Exec(`INSERT INTO accounts (id, key_hash, created_at, last_seen_at) VALUES (?, ?, ?, ?)`,
		a.ID, a.KeyHash, a.CreatedAt, a.LastSeenAt)
	if err != nil {
		return Account{}, fmt.Errorf("create account: %w", err)
	}
	return a, nil
}

func (s *Store) GetAccountByKeyHash(keyHash string) (Account, error) {
	var a Account
	err := s.db.QueryRow(`SELECT id, key_hash, created_at, last_seen_at, last_login_at FROM accounts WHERE key_hash = ?`, keyHash).
		Scan(&a.ID, &a.KeyHash, &a.CreatedAt, &a.LastSeenAt, &a.LastLoginAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return a, nil
}

func (s *Store) AccountExists(id string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE id = ?`, id).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// TouchAccount updates last_seen_at; with login=true it also records last_login_at.
func (s *Store) TouchAccount(id string, now int64, login bool) error {
	if login {
		_, err := s.db.Exec(`UPDATE accounts SET last_seen_at = ?, last_login_at = ? WHERE id = ?`, now, now, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE accounts SET last_seen_at = ? WHERE id = ?`, now, id)
	return err
}

func (s *Store) DeleteAccount(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM query_logs WHERE account_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ── Sessions ────────────────────────────────────────────────────────────────

func (s *Store) CreateSession(tokenHash, accountID string, now, expiresAt int64) error {
	_, err := s.db.Exec(`INSERT INTO sessions (token_hash, account_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, accountID, now, expiresAt)
	return err
}

func (s *Store) GetSessionAccount(tokenHash string, now int64) (string, error) {
	var accountID string
	err := s.db.QueryRow(`SELECT account_id FROM sessions WHERE token_hash = ? AND expires_at > ?`, tokenHash, now).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return accountID, err
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// ── Devices (profiles) ──────────────────────────────────────────────────────

type Device struct {
	ID             string          `json:"id"`
	ProfileID      string          `json:"profile_id"`
	AccountID      string          `json:"account_id"`
	Name           string          `json:"name"`
	Icon           string          `json:"icon"`
	Platform       string          `json:"platform"`
	DeviceType     string          `json:"device_type"`
	CreatedAt      int64           `json:"created_at"`
	Lists          []string        `json:"lists"`
	CustomRules    string          `json:"custom_rules"`
	DNSProvider    string          `json:"dns_provider"`
	PresetID       string          `json:"preset_id"`
	PolicyModules  map[string]bool `json:"policy_modules"`
	RulesVersion   int64           `json:"rules_version"`
	RulesUpdatedAt int64           `json:"rules_updated_at"`
}

type DeviceConfig struct {
	Lists         []string
	CustomRules   string
	DNSProvider   string
	PresetID      string
	PolicyModules map[string]bool
}

const deviceColumns = `id, account_id, name, icon, created_at, lists, custom_rules, dns_provider, preset_id, policy_modules, rules_version, rules_updated_at`

func scanDevice(sc interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var listsJSON, modulesJSON string
	err := sc.Scan(&d.ID, &d.AccountID, &d.Name, &d.Icon, &d.CreatedAt, &listsJSON, &d.CustomRules,
		&d.DNSProvider, &d.PresetID, &modulesJSON, &d.RulesVersion, &d.RulesUpdatedAt)
	if err != nil {
		return Device{}, err
	}
	d.ProfileID = d.ID
	if err := json.Unmarshal([]byte(listsJSON), &d.Lists); err != nil || d.Lists == nil {
		d.Lists = []string{}
	}
	if err := json.Unmarshal([]byte(modulesJSON), &d.PolicyModules); err != nil || d.PolicyModules == nil {
		d.PolicyModules = map[string]bool{}
	}
	return d, nil
}

// CreateDevice inserts a device if the account is under its device limit.
func (s *Store) CreateDevice(d Device, limit int) (Device, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM devices WHERE account_id = ?`, d.AccountID).Scan(&count); err != nil {
		return Device{}, err
	}
	if count >= limit {
		return Device{}, ErrDeviceLimit
	}
	if d.Lists == nil {
		d.Lists = []string{}
	}
	if d.PolicyModules == nil {
		d.PolicyModules = map[string]bool{}
	}
	if d.Name == "" {
		d.Name = "My Device"
	}
	if d.Icon == "" {
		d.Icon = "desktop"
	}
	if d.DNSProvider == "" {
		d.DNSProvider = "automatic"
	}
	if d.CreatedAt == 0 {
		d.CreatedAt = time.Now().Unix()
	}
	if d.RulesVersion == 0 {
		d.RulesVersion = 1
	}
	if d.RulesUpdatedAt == 0 {
		d.RulesUpdatedAt = d.CreatedAt
	}
	listsJSON, _ := json.Marshal(d.Lists)
	modulesJSON, _ := json.Marshal(d.PolicyModules)
	_, err = tx.Exec(`INSERT INTO devices (id, account_id, name, icon, created_at, lists, custom_rules, dns_provider, preset_id, policy_modules, rules_version, rules_updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.AccountID, d.Name, d.Icon, d.CreatedAt, string(listsJSON), d.CustomRules, d.DNSProvider, d.PresetID, string(modulesJSON), d.RulesVersion, d.RulesUpdatedAt)
	if err != nil {
		return Device{}, fmt.Errorf("create device: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	d.ProfileID = d.ID
	return d, nil
}

func (s *Store) ListDevices(accountID string) ([]Device, error) {
	// rowid preserves insertion order even when devices are created within the
	// same second (created_at has second resolution).
	rows, err := s.db.Query(`SELECT `+deviceColumns+` FROM devices WHERE account_id = ? ORDER BY rowid ASC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetDevice(profileID string) (Device, error) {
	d, err := scanDevice(s.db.QueryRow(`SELECT `+deviceColumns+` FROM devices WHERE id = ?`, profileID))
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	return d, err
}

// UpdateDeviceConfig stores a new policy configuration and bumps rules_version.
func (s *Store) UpdateDeviceConfig(profileID, accountID string, cfg DeviceConfig, now int64) (Device, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := scanDevice(tx.QueryRow(`SELECT `+deviceColumns+` FROM devices WHERE id = ?`, profileID))
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, err
	}
	if accountID != "" && cur.AccountID != accountID {
		return Device{}, ErrNotFound
	}
	if cfg.Lists == nil {
		cfg.Lists = []string{}
	}
	if cfg.PolicyModules == nil {
		cfg.PolicyModules = map[string]bool{}
	}
	listsJSON, _ := json.Marshal(cfg.Lists)
	modulesJSON, _ := json.Marshal(cfg.PolicyModules)
	if now <= cur.RulesVersion {
		// rules_version only needs to be monotonic per profile.
		now = cur.RulesVersion + 1
	}
	_, err = tx.Exec(`UPDATE devices SET lists = ?, custom_rules = ?, dns_provider = ?, preset_id = ?, policy_modules = ?, rules_version = ?, rules_updated_at = ? WHERE id = ?`,
		string(listsJSON), cfg.CustomRules, cfg.DNSProvider, cfg.PresetID, string(modulesJSON), now, now, profileID)
	if err != nil {
		return Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	cur.Lists = cfg.Lists
	cur.CustomRules = cfg.CustomRules
	cur.DNSProvider = cfg.DNSProvider
	cur.PresetID = cfg.PresetID
	cur.PolicyModules = cfg.PolicyModules
	cur.RulesVersion = now
	cur.RulesUpdatedAt = now
	return cur, nil
}

func (s *Store) UpdateDeviceMeta(profileID, accountID, name, icon string) (Device, error) {
	cur, err := s.GetDevice(profileID)
	if err != nil {
		return Device{}, err
	}
	if accountID != "" && cur.AccountID != accountID {
		return Device{}, ErrNotFound
	}
	if _, err := s.db.Exec(`UPDATE devices SET name = ?, icon = ? WHERE id = ?`, name, icon, profileID); err != nil {
		return Device{}, err
	}
	cur.Name, cur.Icon = name, icon
	return cur, nil
}

// DeleteDevice removes a device and its query history. The last device of an
// account cannot be deleted.
func (s *Store) DeleteDevice(profileID, accountID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var owner string
	err = tx.QueryRow(`SELECT account_id FROM devices WHERE id = ?`, profileID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if accountID != "" && owner != accountID {
		return ErrNotFound
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM devices WHERE account_id = ?`, owner).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastDevice
	}
	if _, err := tx.Exec(`DELETE FROM query_logs WHERE profile_id = ?`, profileID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, profileID); err != nil {
		return err
	}
	return tx.Commit()
}

// BumpAllRules increments rules_version for every device after a filter-list
// reload and returns the updated devices so callers can notify clients.
func (s *Store) BumpAllRules(now int64) ([]Device, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var maxVersion int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(rules_version), 0) FROM devices`).Scan(&maxVersion); err != nil {
		return nil, err
	}
	v := now
	if v <= maxVersion {
		v = maxVersion + 1
	}
	if _, err := tx.Exec(`UPDATE devices SET rules_version = ?, rules_updated_at = ?`, v, now); err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT ` + deviceColumns + ` FROM devices`)
	if err != nil {
		return nil, err
	}
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) CountDevices(accountID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE account_id = ?`, accountID).Scan(&n)
	return n, err
}

// ── Meta ─────────────────────────────────────────────────────────────────────

func (s *Store) GetMeta(key string) (int64, error) {
	var v int64
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

// EnsureStrings silences unused-import style drift in older Go versions.
var _ = strings.TrimSpace

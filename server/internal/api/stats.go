package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nullroutedns/server/internal/store"
)

// readScope resolves the scope of a read API request and enforces access:
// account routes need the matching session, device routes need the owning
// session, and legacy /api/profile routes accept either the owning session or
// the account key as a Bearer token (which the open-source client uses).
func (s *Server) readScope(w http.ResponseWriter, r *http.Request) (store.Scope, bool) {
	if pid := r.PathValue("profileID"); pid != "" {
		dev, err := s.store.GetDevice(pid)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Profile not found")
			return store.Scope{}, false
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to load profile")
			return store.Scope{}, false
		}
		if aid, ok := s.bearerAccount(r); ok && aid == dev.AccountID {
			return store.Scope{AccountID: dev.AccountID, DeviceID: dev.ID}, true
		}
		if aid, _, ok := s.currentSession(r); ok && aid == dev.AccountID {
			return store.Scope{AccountID: dev.AccountID, DeviceID: dev.ID}, true
		}
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return store.Scope{}, false
	}

	accountID := r.PathValue("accountID")
	sessAid, _, ok := s.currentSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return store.Scope{}, false
	}
	if sessAid != accountID {
		writeError(w, http.StatusForbidden, "Forbidden")
		return store.Scope{}, false
	}
	scope := store.Scope{AccountID: accountID}
	if did := r.PathValue("deviceID"); did != "" {
		dev, err := s.store.GetDevice(did)
		if err != nil || dev.AccountID != accountID {
			writeError(w, http.StatusNotFound, "Device not found")
			return store.Scope{}, false
		}
		scope.DeviceID = did
	}
	return scope, true
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	st, err := s.store.Stats(scope, r.URL.Query().Get("window"), s.cfg.QueryRetentionHours, time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to compute statistics")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleQueries(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := store.QueryFilter{Limit: 50}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		f.Limit = n
	}
	if v := q.Get("cursor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "Invalid cursor")
			return
		}
		f.Cursor = n
	}
	now := time.Now().Unix()
	if v := q.Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "Invalid since value")
			return
		}
		f.Since = n
	}
	if f.Since == 0 {
		hours := store.ParseWindowHours(q.Get("window"), s.cfg.QueryRetentionHours)
		f.Since = now - int64(hours*3600)
	}
	f.Search = q.Get("search")
	action := strings.ToLower(strings.TrimSpace(q.Get("action")))
	if action == "blocked" || action == "allowed" {
		f.Action = action
	}
	page, err := s.store.ListQueries(scope, f, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load queries")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleDomainStats(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.PathValue("domain")), "."))
	if domain == "" || len(domain) > 253 || strings.ContainsAny(domain, " \t\r\n/\\?#%@") {
		writeError(w, http.StatusBadRequest, "Invalid domain")
		return
	}
	ds, err := s.store.DomainStats(scope, domain, r.URL.Query().Get("window"), s.cfg.QueryRetentionHours, time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to compute domain statistics")
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

func (s *Server) handleMindmap(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	hours := store.ParseWindowHours(r.URL.Query().Get("window"), s.cfg.QueryRetentionHours)
	now := time.Now().Unix()
	domains, err := s.store.DomainMap(scope, hours, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to build domain map")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"window_hours": hours,
		"domains":      domains,
		"generated_at": now,
	})
}

// ── Server-Sent Events ──────────────────────────────────────────────────────

func sseStart(w http.ResponseWriter) (*http.ResponseController, bool) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
		return rc, false
	}
	if err := rc.Flush(); err != nil {
		return rc, false
	}
	return rc, true
}

func (s *Server) handleQueryStream(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	keys := []string{"a:" + scope.AccountID}
	if scope.DeviceID != "" {
		keys = []string{"p:" + scope.DeviceID}
	}
	ch, cancel := s.hub.SubscribeQueries(keys)
	defer cancel()
	rc, ok := sseStart(w)
	if !ok {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case data := <-ch:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

func (s *Server) rulesDevice(w http.ResponseWriter, r *http.Request) (store.Device, bool) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return store.Device{}, false
	}
	if scope.DeviceID == "" {
		writeError(w, http.StatusBadRequest, "Rules endpoints require a device profile id")
		return store.Device{}, false
	}
	dev, err := s.store.GetDevice(scope.DeviceID)
	if err != nil {
		writeError(w, http.StatusNotFound, "Profile not found")
		return store.Device{}, false
	}
	return dev, true
}

func rulesPayload(dev store.Device, listsChanged, customChanged bool) []byte {
	payload, _ := json.Marshal(map[string]any{
		"profile_id":           dev.ID,
		"account_id":           dev.AccountID,
		"rules_version":        dev.RulesVersion,
		"rules_updated_at":     dev.RulesUpdatedAt,
		"lists_changed":        listsChanged,
		"custom_rules_changed": customChanged,
	})
	return payload
}

func (s *Server) handleRulesVersion(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.rulesDevice(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile_id":       dev.ID,
		"account_id":       dev.AccountID,
		"rules_version":    dev.RulesVersion,
		"rules_updated_at": dev.RulesUpdatedAt,
	})
}

func (s *Server) handleRulesStream(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.rulesDevice(w, r)
	if !ok {
		return
	}
	ch, cancel := s.hub.SubscribeRules(dev.ID)
	defer cancel()
	rc, ok := sseStart(w)
	if !ok {
		return
	}
	// Send the current version first so a reconnecting client can reconcile.
	if _, err := fmt.Fprintf(w, "data: %s\n\n", rulesPayload(dev, false, false)); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case data := <-ch:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

// ── Apple configuration profile ─────────────────────────────────────────────

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&apos;").Replace(s)
}

func buildAppleProfile(deviceName, dohURL, profileID string) string {
	name := xmlEscape(deviceName)
	url := xmlEscape(dohURL)
	id := xmlEscape(profileID)
	label := "NullRoute DNS"
	if strings.TrimSpace(deviceName) != "" {
		label += " - " + deviceName
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadContent</key>
	<array>
		<dict>
			<key>DNSSettings</key>
			<dict>
				<key>DNSProtocol</key>
				<string>HTTPS</string>
				<key>ServerURL</key>
				<string>` + url + `</string>
			</dict>
			<key>PayloadDescription</key>
			<string>Encrypted DNS-over-HTTPS settings for ` + name + `.</string>
			<key>PayloadDisplayName</key>
			<string>` + xmlEscape(label) + `</string>
			<key>PayloadIdentifier</key>
			<string>com.nullroute.dns.settings.` + id + `</string>
			<key>PayloadType</key>
			<string>com.apple.dnsSettings.managed</string>
			<key>PayloadUUID</key>
			<string>` + newUUID() + `</string>
			<key>PayloadVersion</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>PayloadDescription</key>
	<string>Routes this device's DNS queries through NullRoute DNS over HTTPS.</string>
	<key>PayloadDisplayName</key>
	<string>` + xmlEscape(label) + `</string>
	<key>PayloadIdentifier</key>
	<string>com.nullroute.dns.profile.` + id + `</string>
	<key>PayloadOrganization</key>
	<string>NullRoute DNS</string>
	<key>PayloadRemovalDisallowed</key>
	<false/>
	<key>PayloadType</key>
	<string>Configuration</string>
	<key>PayloadUUID</key>
	<string>` + newUUID() + `</string>
	<key>PayloadVersion</key>
	<integer>1</integer>
</dict>
</plist>
`
}

func (s *Server) handleAppleProfile(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.readScope(w, r)
	if !ok {
		return
	}
	if scope.DeviceID == "" {
		writeError(w, http.StatusBadRequest, "Choose a device to download an Apple profile")
		return
	}
	dev, err := s.store.GetDevice(scope.DeviceID)
	if err != nil {
		writeError(w, http.StatusNotFound, "Device not found")
		return
	}
	body := buildAppleProfile(dev.Name, s.cfg.DoHBaseURL+"/"+dev.ID, dev.ID)
	w.Header().Set("Content-Type", "application/x-apple-aspen-config; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="nullroute-`+dev.ID+`.mobileconfig"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, body)
}

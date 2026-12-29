package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"nullroutedns/server/internal/auth"
	"nullroutedns/server/internal/policy"
	"nullroutedns/server/internal/store"
)

var deviceIcons = map[string]bool{
	"desktop": true, "laptop": true, "phone": true, "tablet": true,
	"tv": true, "console": true, "home": true, "kids": true,
	"browser": true, "router": true, "secure": true, "other": true,
}

func (s *Server) defaultDeviceConfig() (lists []string, modules map[string]bool, preset string) {
	cat := s.lists.Snapshot()
	pol := policy.BuildConfig(cat, s.cfg.CustomRulesLimit, s.cfg.DeviceLimit, s.cfg.QueryRetentionHours)
	for _, p := range pol.Presets {
		if p.ID == policy.PresetStandard {
			lists = append([]string(nil), p.ListIDs...)
			break
		}
	}
	if lists == nil {
		lists = []string{}
	}
	modules = map[string]bool{"adult-content": false, "gambling": false, "social-apps": false}
	return lists, modules, policy.PresetStandard
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if ok, retry := s.limiter.Allow("create:"+ip, 20, time.Hour); !ok {
		w.Header().Set("Retry-After", retrySeconds(retry))
		writeError(w, http.StatusTooManyRequests, "Too many accounts created from this address. Try again later.")
		return
	}
	now := time.Now().Unix()
	lists, modules, preset := s.defaultDeviceConfig()

	var (
		accountID string
		key       string
		device    store.Device
	)
	created := false
	for attempt := 0; attempt < 3 && !created; attempt++ {
		key, _ = auth.GenerateKey()
		accountID = auth.NewAccountID()
		_, err := s.store.CreateAccount(accountID, auth.HashKey(s.cfg.KeyPepper, key), now)
		if err != nil {
			log.Printf("account creation failed: %v", err)
			continue
		}
		device = store.Device{
			ID:             auth.NewProfileID(),
			AccountID:      accountID,
			Name:           "My Device",
			Icon:           "desktop",
			CreatedAt:      now,
			Lists:          lists,
			CustomRules:    "",
			DNSProvider:    "automatic",
			PresetID:       preset,
			PolicyModules:  modules,
			RulesVersion:   1,
			RulesUpdatedAt: now,
		}
		if _, err := s.store.CreateDevice(device, s.cfg.DeviceLimit); err != nil {
			log.Printf("first device creation failed: %v", err)
			_ = s.store.DeleteAccount(accountID)
			continue
		}
		created = true
	}
	if !created {
		writeError(w, http.StatusInternalServerError, "Failed to create account")
		return
	}
	if err := s.newSession(w, accountID, now); err != nil {
		log.Printf("session creation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to create session")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"account_id": accountID,
		"device_id":  device.ID,
		"profile_id": device.ID,
		"token":      key,
		"created_at": now,
	})
}

func retrySeconds(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 1 {
		sec = 1
	}
	return itoa(sec)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if ok, retry := s.limiter.Allow("auth:"+ip, 30, 5*time.Minute); !ok {
		w.Header().Set("Retry-After", retrySeconds(retry))
		writeError(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	normalized, err := auth.NormalizeKey(body.Token)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid account key format")
		return
	}
	acc, err := s.store.GetAccountByKeyHash(auth.HashKey(s.cfg.KeyPepper, normalized))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Account not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Authentication failed")
		return
	}
	now := time.Now().Unix()
	if err := s.newSession(w, acc.ID, now); err != nil {
		writeError(w, http.StatusInternalServerError, "Authentication failed")
		return
	}
	_ = s.store.TouchAccount(acc.ID, now, true)
	devices, err := s.store.ListDevices(acc.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load devices")
		return
	}
	primary := ""
	if len(devices) > 0 {
		primary = devices[0].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account_id": acc.ID,
		"primary_id": primary,
		"profile_id": primary,
		"devices":    devices,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(auth.HashSessionToken(c.Value))
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	devices, _ := s.store.ListDevices(accountID)
	if err := s.store.DeleteAccount(accountID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Account not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to delete account")
		return
	}
	for _, d := range devices {
		s.engine.InvalidateProfile(d.ID)
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// ── Devices ─────────────────────────────────────────────────────────────────

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	devices, err := s.store.ListDevices(accountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load devices")
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

func validDeviceName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", false
	}
	return name, true
}

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	var body struct {
		Name string `json:"name"`
		Icon string `json:"icon"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, ok := validDeviceName(body.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, "Device name must be between 1 and 60 characters")
		return
	}
	icon := strings.ToLower(strings.TrimSpace(body.Icon))
	if icon == "" {
		icon = "desktop"
	}
	if !deviceIcons[icon] {
		writeError(w, http.StatusBadRequest, "Unknown device icon")
		return
	}
	lists, modules, preset := s.defaultDeviceConfig()
	now := time.Now().Unix()
	dev, err := s.store.CreateDevice(store.Device{
		ID: auth.NewProfileID(), AccountID: accountID, Name: name, Icon: icon, CreatedAt: now,
		Lists: lists, DNSProvider: "automatic", PresetID: preset, PolicyModules: modules,
		RulesVersion: 1, RulesUpdatedAt: now,
	}, s.cfg.DeviceLimit)
	if errors.Is(err, store.ErrDeviceLimit) {
		writeErrorCode(w, http.StatusConflict, "device_limit_reached", "Free accounts include up to "+itoa(s.cfg.DeviceLimit)+" device profiles.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create device")
		return
	}
	writeJSON(w, http.StatusCreated, dev)
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	deviceID := r.PathValue("deviceID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	cur, err := s.store.GetDevice(deviceID)
	if err != nil || cur.AccountID != accountID {
		writeError(w, http.StatusNotFound, "Device not found")
		return
	}
	var body struct {
		Name *string `json:"name"`
		Icon *string `json:"icon"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := cur.Name
	if body.Name != nil {
		var ok bool
		name, ok = validDeviceName(*body.Name)
		if !ok {
			writeError(w, http.StatusBadRequest, "Device name must be between 1 and 60 characters")
			return
		}
	}
	icon := cur.Icon
	if body.Icon != nil {
		icon = strings.ToLower(strings.TrimSpace(*body.Icon))
		if !deviceIcons[icon] {
			writeError(w, http.StatusBadRequest, "Unknown device icon")
			return
		}
	}
	updated, err := s.store.UpdateDeviceMeta(deviceID, accountID, name, icon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to update device")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	deviceID := r.PathValue("deviceID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	err := s.store.DeleteDevice(deviceID, accountID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Device not found")
		return
	}
	if errors.Is(err, store.ErrLastDevice) {
		writeErrorCode(w, http.StatusConflict, "last_device", "An account needs at least one device.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete device")
		return
	}
	s.engine.InvalidateProfile(deviceID)
	w.WriteHeader(http.StatusNoContent)
}

// ── Profile config ──────────────────────────────────────────────────────────

type deviceConfigRequest struct {
	Lists         *[]string       `json:"lists"`
	CustomRules   *string         `json:"custom_rules"`
	DNSProvider   *string         `json:"dns_provider"`
	PresetID      *string         `json:"preset_id"`
	PolicyModules map[string]bool `json:"policy_modules"`
}

// applyDeviceConfig validates a config request and persists it, returning the
// updated device. It writes the HTTP error itself when validation fails.
func (s *Server) applyDeviceConfig(w http.ResponseWriter, r *http.Request, existing store.Device, allowBearer bool) (store.Device, bool) {
	var body deviceConfigRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return store.Device{}, false
	}
	cfg := store.DeviceConfig{
		Lists:         append([]string(nil), existing.Lists...),
		CustomRules:   existing.CustomRules,
		DNSProvider:   existing.DNSProvider,
		PresetID:      existing.PresetID,
		PolicyModules: policy.NormalizeModules(existing.PolicyModules),
	}
	if body.Lists != nil {
		cat := s.lists.Snapshot()
		seen := make(map[string]bool)
		lists := []string{}
		for _, id := range *body.Lists {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			if !cat.Has(id) {
				writeError(w, http.StatusBadRequest, "Unknown filter list: "+id)
				return store.Device{}, false
			}
			seen[id] = true
			lists = append(lists, id)
		}
		if len(lists) > 200 {
			writeError(w, http.StatusBadRequest, "Too many filter lists selected")
			return store.Device{}, false
		}
		cfg.Lists = lists
	}
	if body.CustomRules != nil {
		clean, err := policy.CleanRules(*body.CustomRules, s.cfg.CustomRulesLimit)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return store.Device{}, false
		}
		cfg.CustomRules = clean
	}
	if body.DNSProvider != nil {
		p := strings.ToLower(strings.TrimSpace(*body.DNSProvider))
		if !policy.ValidDNSProvider(p) {
			writeError(w, http.StatusBadRequest, "Unknown DNS provider")
			return store.Device{}, false
		}
		cfg.DNSProvider = p
	}
	if body.PresetID != nil {
		p := strings.ToLower(strings.TrimSpace(*body.PresetID))
		if p == "" {
			p = policy.PresetCustom
		}
		if !policy.ValidPreset(p) {
			writeError(w, http.StatusBadRequest, "Unknown protection preset")
			return store.Device{}, false
		}
		cfg.PresetID = p
	}
	if body.PolicyModules != nil {
		for id := range body.PolicyModules {
			if _, ok := policy.ModuleCategories[id]; !ok {
				writeError(w, http.StatusBadRequest, "Unknown policy module: "+id)
				return store.Device{}, false
			}
		}
		cfg.PolicyModules = policy.NormalizeModules(body.PolicyModules)
	}
	now := time.Now().Unix()
	updated, err := s.store.UpdateDeviceConfig(existing.ID, existing.AccountID, cfg, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save configuration")
		return store.Device{}, false
	}
	s.engine.InvalidateProfile(existing.ID)

	listsChanged := !equalStrings(existing.Lists, updated.Lists) || !equalModules(existing.PolicyModules, updated.PolicyModules)
	rulesChanged := existing.CustomRules != updated.CustomRules
	ev := map[string]any{
		"profile_id":           updated.ID,
		"account_id":           updated.AccountID,
		"rules_version":        updated.RulesVersion,
		"rules_updated_at":     updated.RulesUpdatedAt,
		"lists_changed":        listsChanged,
		"custom_rules_changed": rulesChanged,
	}
	if payload, err := json.Marshal(ev); err == nil {
		s.hub.PublishRules(updated.ID, payload)
	}
	return updated, true
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalModules(a, b map[string]bool) bool {
	for _, id := range []string{"adult-content", "gambling", "social-apps"} {
		if a[id] != b[id] {
			return false
		}
	}
	return true
}

func (s *Server) handlePutDevice(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	deviceID := r.PathValue("deviceID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	existing, err := s.store.GetDevice(deviceID)
	if err != nil || existing.AccountID != accountID {
		writeError(w, http.StatusNotFound, "Device not found")
		return
	}
	if updated, ok := s.applyDeviceConfig(w, r, existing, false); ok {
		writeJSON(w, http.StatusOK, updated)
	}
}

// authorizeProfile reads a profile using either an account key (Bearer) or a
// dashboard session cookie.
func (s *Server) authorizeProfile(r *http.Request, profileID string) (store.Device, bool) {
	dev, err := s.store.GetDevice(profileID)
	if err != nil {
		return store.Device{}, false
	}
	if aid, ok := s.bearerAccount(r); ok && aid == dev.AccountID {
		return dev, true
	}
	if aid, _, ok := s.currentSession(r); ok && aid == dev.AccountID {
		return dev, true
	}
	return store.Device{}, false
}

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authorizeProfile(r, r.PathValue("profileID"))
	if !ok {
		// Distinguish missing auth from missing profile.
		if _, _, hasSession := s.currentSession(r); !hasSession {
			if _, hasBearer := s.bearerAccount(r); !hasBearer {
				writeError(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
		}
		writeError(w, http.StatusNotFound, "Profile not found")
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handlePutProfile(w http.ResponseWriter, r *http.Request) {
	profileID := r.PathValue("profileID")
	dev, ok := s.authorizeProfile(r, profileID)
	if !ok {
		if _, _, hasSession := s.currentSession(r); !hasSession {
			if _, hasBearer := s.bearerAccount(r); !hasBearer {
				writeError(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
		}
		writeError(w, http.StatusNotFound, "Profile not found")
		return
	}
	if updated, ok := s.applyDeviceConfig(w, r, dev, true); ok {
		writeJSON(w, http.StatusOK, updated)
	}
}

// ── History deletion ────────────────────────────────────────────────────────

func (s *Server) handleDeleteAccountQueries(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	scope := store.Scope{AccountID: accountID}
	if deviceID := strings.TrimSpace(r.URL.Query().Get("device")); deviceID != "" {
		dev, err := s.store.GetDevice(deviceID)
		if err != nil || dev.AccountID != accountID {
			writeError(w, http.StatusNotFound, "Device not found")
			return
		}
		scope.DeviceID = deviceID
	}
	deleted, err := s.store.DeleteQueries(scope)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete query history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted_queries": deleted})
}

func (s *Server) handleDeleteDeviceQueries(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("accountID")
	deviceID := r.PathValue("deviceID")
	if !s.requireSession(w, r, accountID) {
		return
	}
	dev, err := s.store.GetDevice(deviceID)
	if err != nil || dev.AccountID != accountID {
		writeError(w, http.StatusNotFound, "Device not found")
		return
	}
	deleted, err := s.store.DeleteQueries(store.Scope{AccountID: accountID, DeviceID: deviceID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete query history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted_queries": deleted})
}

func (s *Server) handleDeleteProfileQueries(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authorizeProfile(r, r.PathValue("profileID"))
	if !ok {
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	deleted, err := s.store.DeleteQueries(store.Scope{AccountID: dev.AccountID, DeviceID: dev.ID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete query history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted_queries": deleted})
}

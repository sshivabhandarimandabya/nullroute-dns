// Package api wires the HTTP API, dashboard static files, install scripts, and
// DoH endpoint for NullRoute DNS.
package api

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"nullroutedns/server/internal/auth"
	"nullroutedns/server/internal/config"
	"nullroutedns/server/internal/dnssrv"
	"nullroutedns/server/internal/hub"
	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/policy"
	"nullroutedns/server/internal/store"
)

const sessionCookieName = "nr_session"

//go:embed install/install.sh.tmpl install/install.ps1.tmpl
var installFS embed.FS

type Server struct {
	cfg     config.Config
	store   *store.Store
	lists   *lists.Store
	engine  *dnssrv.Engine
	hub     *hub.Hub
	limiter *auth.RateLimiter
	mux     *http.ServeMux
	started time.Time
}

func New(cfg config.Config, st *store.Store, ls *lists.Store, engine *dnssrv.Engine, h *hub.Hub) *Server {
	s := &Server{
		cfg: cfg, store: st, lists: ls, engine: engine, hub: h,
		limiter: auth.NewRateLimiter(), mux: http.NewServeMux(), started: time.Now(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux
	// Public metadata
	m.HandleFunc("GET /api/config", s.handleConfig)
	m.HandleFunc("GET /api/lists", s.handleLists)
	m.HandleFunc("GET /api/policy", s.handlePolicy)
	m.HandleFunc("GET /api/public/proof", s.handleProof)
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /healthz", s.handleHealth)
	m.HandleFunc("GET /client/version", s.handleClientVersion)
	m.HandleFunc("GET /install.sh", s.handleInstallSh)
	m.HandleFunc("GET /install.ps1", s.handleInstallPS1)

	// Auth and account lifecycle
	m.HandleFunc("POST /api/account", s.handleCreateAccount)
	m.HandleFunc("POST /api/auth", s.handleAuth)
	m.HandleFunc("POST /api/logout", s.handleLogout)
	m.HandleFunc("DELETE /api/account/{accountID}", s.handleDeleteAccount)

	// Devices (profiles)
	m.HandleFunc("GET /api/account/{accountID}/devices", s.handleListDevices)
	m.HandleFunc("POST /api/account/{accountID}/devices", s.handleCreateDevice)
	m.HandleFunc("PUT /api/account/{accountID}/device/{deviceID}", s.handlePutDevice)
	m.HandleFunc("PATCH /api/account/{accountID}/device/{deviceID}", s.handlePatchDevice)
	m.HandleFunc("DELETE /api/account/{accountID}/device/{deviceID}", s.handleDeleteDevice)
	m.HandleFunc("GET /api/account/{accountID}/device/{deviceID}/apple-profile", s.handleAppleProfile)

	// History deletion
	m.HandleFunc("DELETE /api/account/{accountID}/queries", s.handleDeleteAccountQueries)
	m.HandleFunc("DELETE /api/account/{accountID}/device/{deviceID}/queries", s.handleDeleteDeviceQueries)
	m.HandleFunc("DELETE /api/profile/{profileID}/queries", s.handleDeleteProfileQueries)

	// Legacy single-profile API (used by the open-source client and older dashboards)
	m.HandleFunc("GET /api/profile/{profileID}", s.handleGetProfile)
	m.HandleFunc("PUT /api/profile/{profileID}", s.handlePutProfile)

	// Read APIs exist for three scopes: one account (all devices), one device,
	// and the legacy profile alias (which is the same device).
	for _, base := range []string{
		"/api/account/{accountID}",
		"/api/account/{accountID}/device/{deviceID}",
		"/api/profile/{profileID}",
	} {
		m.HandleFunc("GET "+base+"/stats", s.handleStats)
		m.HandleFunc("GET "+base+"/queries", s.handleQueries)
		m.HandleFunc("GET "+base+"/stream", s.handleQueryStream)
		m.HandleFunc("GET "+base+"/mindmap", s.handleMindmap)
		m.HandleFunc("GET "+base+"/rules/version", s.handleRulesVersion)
		m.HandleFunc("GET "+base+"/rules/stream", s.handleRulesStream)
		m.HandleFunc("GET "+base+"/domain/{domain}/stats", s.handleDomainStats)
		m.HandleFunc("GET "+base+"/domain/{domain}/map", s.handleDomainStats)
	}

	// DNS-over-HTTPS on the dashboard host
	m.HandleFunc("GET /dns-query/{profileID}", s.handleDoHPath)
	m.HandleFunc("POST /dns-query/{profileID}", s.handleDoHPath)

	// Dashboard SPA and static assets
	m.HandleFunc("/", s.handleStatic)
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	core := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.IsDoHHost(hostOnly(r.Host)) {
			s.serveDoHHost(w, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
	return s.securityHeaders(s.csrfGuard(s.accessLog(core)))
}

func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return strings.TrimSuffix(strings.ToLower(h), ".")
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// serveDoHHost handles requests addressed to a DoH hostname. Both
// /<profileID> and /dns-query/<profileID> are accepted so a DOH_BASE_URL of
// https://<doh-host>/dns-query works with clients and installers that append
// "/<profile-id>" to it.
func (s *Server) serveDoHHost(w http.ResponseWriter, r *http.Request) {
	p := strings.Trim(r.URL.Path, "/")
	if p == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "NullRoute DNS DNS-over-HTTPS endpoint. Use https://<host>/<profile-id>.\n")
		return
	}
	p = strings.TrimPrefix(p, "dns-query/")
	if p == "" || strings.Contains(p, "/") {
		http.NotFound(w, r)
		return
	}
	s.engine.ServeDoH(w, r, p)
}

func (s *Server) handleDoHPath(w http.ResponseWriter, r *http.Request) {
	s.engine.ServeDoH(w, r, r.PathValue("profileID"))
}

// ── Middleware ──────────────────────────────────────────────────────────────

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasSuffix(r.URL.Path, "/stream") || r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, redactedAPIPath(r.URL.Path), sw.status, time.Since(start).Round(time.Millisecond))
	})
}

// redactedAPIPath hides the domain segment of /domain/<name>/... API paths so
// operational access logs never contain queried domain names.
func redactedAPIPath(p string) string {
	const marker = "/domain/"
	i := strings.Index(p, marker)
	if i < 0 {
		return p
	}
	rest := p[i+len(marker):]
	out := p[:i+len(marker)] + "{domain}"
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		out += rest[j:]
	}
	return out
}

// trustedOrigin reports whether an Origin header belongs to this deployment.
// Browsers send Origin on cross-site state-changing requests, so requiring it
// to match the request host (or the proxy-forwarded host, or the configured
// PUBLIC_URL host and scheme) blocks CSRF without tokens. The PUBLIC_URL match
// also keeps forms working behind proxies that rewrite the Host header.
func (s *Server) trustedOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if s.cfg.TrustProxy {
		if xf := r.Header.Get("X-Forwarded-Host"); xf != "" {
			first, _, _ := strings.Cut(xf, ",")
			if strings.EqualFold(strings.TrimSpace(first), u.Host) {
				return true
			}
		}
	}
	if pu, err := url.Parse(s.cfg.PublicURL); err == nil && pu.Host != "" &&
		strings.EqualFold(pu.Host, u.Host) && strings.EqualFold(pu.Scheme, u.Scheme) {
		return true
	}
	return false
}

func (s *Server) csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if strings.HasPrefix(r.URL.Path, "/api/") {
				if origin := r.Header.Get("Origin"); origin != "" {
					if !s.trustedOrigin(r, origin) {
						writeError(w, http.StatusForbidden, "Cross-origin request rejected")
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if !strings.HasPrefix(r.URL.Path, "/dns-query/") && !s.cfg.IsDoHHost(hostOnly(r.Host)) {
			h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		}
		if s.cfg.SecureCookies {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// ── Response helpers ────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeErrorCode(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

const maxJSONBody = 1 << 20

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if mt, _, err := mime.ParseMediaType(ct); err != nil || mt != "application/json" {
			return errors.New("Content-Type must be application/json")
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return errors.New("request body is too large")
		}
		return errors.New("invalid JSON body")
	}
	return nil
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if first, _, ok := strings.Cut(xff, ","); ok {
				return strings.TrimSpace(first)
			}
			return strings.TrimSpace(xff)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ── Public metadata handlers ────────────────────────────────────────────────

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"brand":                 s.cfg.Brand,
		"public_url":            s.cfg.PublicURL,
		"doh_url_base":          s.cfg.DoHBaseURL,
		"dot_hostname_suffix":   s.cfg.DoTHostnameSuffix,
		"release_repo":          s.cfg.ReleaseRepo,
		"device_limit":          s.cfg.DeviceLimit,
		"custom_rules_limit":    s.cfg.CustomRulesLimit,
		"query_retention_hours": s.cfg.QueryRetentionHours,
		"client_version":        s.cfg.LatestClientVersion,
		"install_sh_url":        s.cfg.PublicURL + "/install.sh",
		"install_ps1_url":       s.cfg.PublicURL + "/install.ps1",
		"doh_hosts":             s.cfg.DoHHosts,
		"dot_enabled":           s.cfg.DotListen != "",
	})
}

func (s *Server) handleLists(w http.ResponseWriter, r *http.Request) {
	cat := s.lists.Snapshot()
	updated := ""
	stale := true
	if t := cat.UpdatedAt(); !t.IsZero() {
		updated = t.UTC().Format(time.RFC3339)
		stale = time.Since(t) > 72*time.Hour
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"lists":         cat.Lists(),
		"updated_at":    updated,
		"total_domains": cat.TotalDomains(),
		"stale":         stale,
	})
}

func (s *Server) handlePolicy(w http.ResponseWriter, r *http.Request) {
	cat := s.lists.Snapshot()
	pc := policy.BuildConfig(cat, s.cfg.CustomRulesLimit, s.cfg.DeviceLimit, s.cfg.QueryRetentionHours)
	// Resolver addresses are shown only to signed-in accounts; anonymous
	// visitors (landing pages) see the pool state only.
	_, _, signedIn := s.currentSession(r)
	if !signedIn {
		_, signedIn = s.bearerAccount(r)
	}
	for i := range pc.DNSProviders {
		p := &pc.DNSProviders[i]
		p.Pool = s.engine.ProviderPool(p.ID)
		if signedIn {
			p.Resolvers = s.engine.ProviderResolvers(p.ID)
		}
	}
	writeJSON(w, http.StatusOK, pc)
}

func (s *Server) handleProof(w http.ResponseWriter, r *http.Request) {
	proof, err := s.store.Proof(90, time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load public summary")
		return
	}
	writeJSON(w, http.StatusOK, proof)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	code := http.StatusOK
	if err := s.store.DB().Ping(); err != nil {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{"status": status, "time": time.Now().UTC().Format(time.RFC3339), "uptime_seconds": int64(time.Since(s.started).Seconds())})
}

func (s *Server) handleClientVersion(w http.ResponseWriter, r *http.Request) {
	if s.cfg.LatestClientVersion == "" {
		http.Error(w, "no client release configured", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, strings.TrimPrefix(s.cfg.LatestClientVersion, "v")+"\n")
}

func sanitizeRepo(repo string) string {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "your-org/nullroutedns"
	}
	for _, r := range repo {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '/') {
			return "your-org/nullroutedns"
		}
	}
	if strings.Count(repo, "/") != 1 {
		return "your-org/nullroutedns"
	}
	return repo
}

func (s *Server) renderInstallScript(name string) ([]byte, error) {
	raw, err := fs.ReadFile(installFS, "install/"+name)
	if err != nil {
		return nil, err
	}
	repl := strings.NewReplacer(
		"__RELEASE_REPO__", sanitizeRepo(s.cfg.ReleaseRepo),
		"__DOH_BASE__", s.cfg.DoHBaseURL,
		"__API_BASE__", s.cfg.PublicURL,
		// The installers need the exact GitHub tag ("v1.2.3"); /client/version
		// strips the leading "v" for the client's semver updater instead.
		"__LATEST_VERSION__", s.cfg.LatestClientVersion,
	)
	return []byte(repl.Replace(string(raw))), nil
}

func (s *Server) handleInstallSh(w http.ResponseWriter, r *http.Request) {
	body, err := s.renderInstallScript("install.sh.tmpl")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Installer template unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (s *Server) handleInstallPS1(w http.ResponseWriter, r *http.Request) {
	body, err := s.renderInstallScript("install.ps1.tmpl")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Installer template unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// ── Static dashboard ────────────────────────────────────────────────────────

var spaRoutes = map[string]bool{
	"/": true, "/filters": true, "/privacy": true, "/terms": true,
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	webDir := s.cfg.WebDir
	indexPath := filepath.Join(webDir, "index.html")
	if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "NullRoute DNS API is running.\nThe web dashboard is not built yet. Run: cd web && npm install && npm run build\n")
		return
	}

	clean := path.Clean("/" + r.URL.Path)
	for _, seg := range strings.Split(clean, "/") {
		if strings.HasPrefix(seg, ".") && seg != "" {
			http.NotFound(w, r)
			return
		}
	}
	full := filepath.Join(webDir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	rel, err := filepath.Rel(webDir, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		http.NotFound(w, r)
		return
	}
	if info, err := os.Stat(full); err == nil && !info.IsDir() {
		if strings.HasPrefix(clean, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if clean == "/theme-init.js" {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		http.ServeFile(w, r, full)
		return
	}
	if spaRoutes[clean] || !strings.HasPrefix(clean, "/assets/") && filepath.Ext(clean) == "" {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexPath)
		return
	}
	http.NotFound(w, r)
}

// ── Auth helpers ────────────────────────────────────────────────────────────

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

// currentSession returns the authenticated account and session hash.
func (s *Server) currentSession(r *http.Request) (accountID, sessionHash string, ok bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return "", "", false
	}
	hash := auth.HashSessionToken(c.Value)
	aid, err := s.store.GetSessionAccount(hash, time.Now().Unix())
	if err != nil {
		return "", "", false
	}
	return aid, hash, true
}

// bearerAccount authenticates an `Authorization: Bearer <account key>` header.
func (s *Server) bearerAccount(r *http.Request) (string, bool) {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if h == "" {
		return "", false
	}
	scheme, raw, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	normalized, err := auth.NormalizeKey(raw)
	if err != nil {
		return "", false
	}
	acc, err := s.store.GetAccountByKeyHash(auth.HashKey(s.cfg.KeyPepper, normalized))
	if err != nil {
		return "", false
	}
	return acc.ID, true
}

// requireSession verifies the session cookie and that it owns accountID.
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request, accountID string) bool {
	aid, _, ok := s.currentSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return false
	}
	if aid != accountID {
		writeError(w, http.StatusForbidden, "Forbidden")
		return false
	}
	return true
}

func (s *Server) newSession(w http.ResponseWriter, accountID string, now int64) error {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	expires := now + int64(s.cfg.SessionTTLDays)*86400
	if err := s.store.CreateSession(hash, accountID, now, expires); err != nil {
		return err
	}
	s.setSessionCookie(w, token, s.cfg.SessionTTLDays*86400)
	return nil
}

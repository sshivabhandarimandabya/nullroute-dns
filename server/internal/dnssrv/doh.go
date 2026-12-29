package dnssrv

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/miekg/dns"
)

const maxDoHMessage = 65535

// ServeDoH handles one RFC 8484 DNS-over-HTTPS request for profileID.
// GET uses ?dns=<base64url>; POST accepts application/dns-message.
func (e *Engine) ServeDoH(w http.ResponseWriter, r *http.Request, profileID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isProfileID(profileID) {
		http.Error(w, "invalid profile id", http.StatusBadRequest)
		return
	}
	if !e.ProfileExists(profileID) {
		http.Error(w, "unknown profile", http.StatusNotFound)
		return
	}

	var wire []byte
	var err error
	if r.Method == http.MethodGet {
		raw := r.URL.Query().Get("dns")
		if raw == "" {
			http.Error(w, "missing dns query parameter", http.StatusBadRequest)
			return
		}
		wire, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
		if err != nil {
			http.Error(w, "invalid dns query parameter", http.StatusBadRequest)
			return
		}
	} else {
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if !strings.HasPrefix(ct, "application/dns-message") {
			http.Error(w, "content type must be application/dns-message", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxDoHMessage)
		wire, err = io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "dns message too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "read request failed", http.StatusBadRequest)
			return
		}
	}
	if len(wire) < 12 {
		http.Error(w, "dns message too short", http.StatusBadRequest)
		return
	}

	req := new(dns.Msg)
	if err := req.Unpack(wire); err != nil {
		http.Error(w, "malformed dns message", http.StatusBadRequest)
		return
	}
	if req.Response {
		http.Error(w, "expected a DNS query", http.StatusBadRequest)
		return
	}
	resp := e.Handle(r.Context(), profileID, req, "doh")
	if resp == nil {
		http.Error(w, "dns processing failed", http.StatusInternalServerError)
		return
	}
	out, err := resp.Pack()
	if err != nil {
		http.Error(w, "failed to encode dns response", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/dns-message")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconvItoa(len(out)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

package dnssrv

import (
	"context"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"nullroutedns/server/internal/dnsup"
	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/policy"
	"nullroutedns/server/internal/store"
)

const blockTTL = 60

// Engine evaluates DNS queries against profile policies and forwards allowed
// queries upstream.
type Engine struct {
	store  *store.Store
	lists  *lists.Store
	router *dnsup.Router
	logger *Logger

	cacheMu sync.RWMutex
	cache   map[string]*cacheEntry
	gen     uint64 // bumped on every invalidation; guards cache fills
}

type cacheEntry struct {
	device   store.Device
	compiled *policy.Compiled
}

func NewEngine(st *store.Store, ls *lists.Store, router *dnsup.Router, logger *Logger) *Engine {
	return &Engine{store: st, lists: ls, router: router, logger: logger, cache: make(map[string]*cacheEntry)}
}

// ResolveProfile returns the compiled policy for profileID. found is false
// when no such device exists.
func (e *Engine) ResolveProfile(profileID string) (compiled *policy.Compiled, found bool) {
	if !isProfileID(profileID) {
		return nil, false
	}
	for attempt := 0; ; attempt++ {
		e.cacheMu.RLock()
		entry := e.cache[profileID]
		gen := e.gen
		e.cacheMu.RUnlock()
		if entry != nil {
			return entry.compiled, true
		}
		dev, err := e.store.GetDevice(profileID)
		if err != nil {
			return nil, false
		}
		cat := e.lists.Snapshot()
		effective := policy.EffectiveListIDs(cat, dev.Lists, dev.PolicyModules)
		c := policy.Compile(dev.ID, dev.AccountID, dev.RulesVersion, effective, dev.CustomRules, dev.DNSProvider, cat)
		entry = &cacheEntry{device: dev, compiled: c}
		e.cacheMu.Lock()
		// Cache only when no invalidation happened while we were compiling;
		// otherwise retry so a committed config change cannot leave a stale
		// compiled policy behind. After several racing writes, return the
		// fresh compile without caching.
		if e.gen == gen || attempt >= 3 {
			if e.gen == gen {
				e.cache[profileID] = entry
			}
			e.cacheMu.Unlock()
			return c, true
		}
		e.cacheMu.Unlock()
	}
}

// ProfileExists reports whether a profile is known to the service.
func (e *Engine) ProfileExists(profileID string) bool {
	_, ok := e.ResolveProfile(profileID)
	return ok
}

// ProviderPool reports how a DNS provider is routed right now: "default"
// (no dedicated pool), "dedicated", or "fallback" (pool failed recently, so
// queries use the default pool until it is retried).
func (e *Engine) ProviderPool(provider string) string {
	return e.router.PoolState(provider)
}

// ProviderResolvers returns the display labels of the upstreams that queries
// for provider use right now (the dedicated pool while it is serving,
// otherwise the default pool).
func (e *Engine) ProviderResolvers(provider string) []string {
	return e.router.ActiveResolvers(provider)
}

// InvalidateProfile drops the cached policy for one profile after a change.
func (e *Engine) InvalidateProfile(profileID string) {
	e.cacheMu.Lock()
	delete(e.cache, profileID)
	e.gen++
	e.cacheMu.Unlock()
}

// InvalidateAll drops every cached policy (after a list reload).
func (e *Engine) InvalidateAll() {
	e.cacheMu.Lock()
	e.cache = make(map[string]*cacheEntry)
	e.gen++
	e.cacheMu.Unlock()
}

func isProfileID(id string) bool {
	if id == "" || len(id) > 64 || id[0] == '-' {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Handle evaluates one DNS message for profileID and returns the response.
// transport is "doh" or "dot" and is only used for diagnostics.
func (e *Engine) Handle(ctx context.Context, profileID string, req *dns.Msg, transport string) *dns.Msg {
	start := time.Now()
	if req == nil {
		return nil
	}
	compiled, found := e.ResolveProfile(profileID)
	qtype := ""
	domain := ""
	if len(req.Question) == 1 {
		q := req.Question[0]
		domain = strings.ToLower(strings.TrimSuffix(q.Name, "."))
		qtype = dns.TypeToString[q.Qtype]
		if qtype == "" {
			qtype = "TYPE" + strconv.Itoa(int(q.Qtype))
		}
	}
	if !found {
		resp := new(dns.Msg)
		resp.SetRcode(req, dns.RcodeRefused)
		return resp
	}

	// Non-standard messages (no question, opcode != QUERY, multiple questions)
	// cannot be filtered; forward them unchanged.
	if req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 {
		resp, err := e.forward(ctx, compiled.DNSProvider, req)
		if err != nil {
			out := new(dns.Msg)
			out.SetRcode(req, dns.RcodeServerFailure)
			return out
		}
		e.record(compiled, domain, qtype, "allowed", "", start, resp.Rcode)
		return resp
	}

	q := req.Question[0]
	if q.Qclass != dns.ClassINET {
		resp, err := e.forward(ctx, compiled.DNSProvider, req)
		if err != nil {
			out := new(dns.Msg)
			out.SetRcode(req, dns.RcodeServerFailure)
			return out
		}
		e.record(compiled, domain, qtype, "allowed", "", start, resp.Rcode)
		return resp
	}

	if blocked, matched := compiled.Decide(domain); blocked {
		resp := blockedResponse(req)
		e.record(compiled, domain, qtype, "blocked", matched, start, resp.Rcode)
		return resp
	}

	resp, err := e.forward(ctx, compiled.DNSProvider, req)
	if err != nil {
		out := new(dns.Msg)
		out.SetRcode(req, dns.RcodeServerFailure)
		e.record(compiled, domain, qtype, "allowed", "", start, out.Rcode)
		return out
	}
	e.record(compiled, domain, qtype, "allowed", "", start, resp.Rcode)
	return resp
}

// forward sends an allowed query to the upstream pool for the device's DNS
// provider. The router falls back to the default pool when that provider has
// no pool or its pool does not answer.
func (e *Engine) forward(ctx context.Context, provider string, req *dns.Msg) (*dns.Msg, error) {
	resp, err := e.router.Exchange(ctx, provider, req)
	if err != nil {
		return nil, err
	}
	resp.Id = req.Id
	return resp, nil
}

func blockedResponse(req *dns.Msg) *dns.Msg {
	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.Authoritative = false
	resp.RecursionAvailable = true
	resp.RecursionDesired = req.RecursionDesired
	if opt := req.IsEdns0(); opt != nil {
		resp.SetEdns0(1232, false)
	}
	q := req.Question[0]
	switch q.Qtype {
	case dns.TypeA:
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: blockTTL},
			A:   net.IPv4zero.To4(),
		})
	case dns.TypeAAAA:
		resp.Answer = append(resp.Answer, &dns.AAAA{
			Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: blockTTL},
			AAAA: net.IPv6zero,
		})
	}
	// Other types receive NOERROR with no answers (NODATA), which browsers and
	// apps handle cleanly for HTTPS/SVCB and mail-related lookups.
	resp.Rcode = dns.RcodeSuccess
	return resp
}

func (e *Engine) record(compiled *policy.Compiled, domain, qtype, action, matched string, start time.Time, rcode int) {
	if e.logger == nil {
		return
	}
	now := time.Now()
	ms := math.Round(float64(now.Sub(start).Microseconds())/10) / 100 // 2 decimal places
	rec := store.LogRecord{
		QueryEntry: store.QueryEntry{
			ProfileID:   compiled.ProfileID,
			DeviceID:    compiled.ProfileID,
			Domain:      domain,
			QueryType:   qtype,
			Action:      action,
			MatchedList: matched,
			LatencyMs:   ms,
			RCode:       rcode,
			Timestamp:   now.Unix(),
			TsNs:        now.UnixNano(),
		},
		AccountID: compiled.AccountID,
		TsNs:      now.UnixNano(),
	}
	e.logger.Record(rec)
}

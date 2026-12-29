package dnsup

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"nullroutedns/server/internal/providers"
)

// PoolState values describe how queries for a DNS provider are routed now.
const (
	// PoolDefault means the provider has no dedicated pool (automatic, unset,
	// disabled, or unknown) and queries always use the default UPSTREAM_DNS pool.
	PoolDefault = "default"
	// PoolDedicated means queries try the provider's own pool first.
	PoolDedicated = "dedicated"
	// PoolFallback means the provider's pool failed recently; queries use the
	// default pool until the cooldown ends and the pool is tried again.
	PoolFallback = "fallback"
)

const (
	// providerCooldown is how long a failed provider pool is skipped before it
	// is probed again.
	providerCooldown = 30 * time.Second
	// providerAttempt is how long each upstream in a provider pool gets to
	// answer. Every upstream gets its own attempt, so a slow first resolver
	// cannot use up the time reserved for the next one.
	providerAttempt = 2500 * time.Millisecond
)

// Router sends each query to the upstream pool of a DNS provider and falls
// back to the default pool when that provider has no pool or its pool fails.
// The default pool is built from UPSTREAM_DNS.
type Router struct {
	def       *Pool
	providers map[string]*providerPool

	cooldown time.Duration // providerCooldown; shortened by tests
	attempt  time.Duration // providerAttempt; shortened by tests
}

type providerPool struct {
	pool *Pool

	mu        sync.Mutex
	downUntil time.Time
}

// NewRouter builds the default pool from defaultTargets and one pool per entry
// in providerTargets. Provider ids are case-insensitive. An empty or nil
// providerTargets map routes every query through the default pool.
func NewRouter(defaultTargets []string, providerTargets map[string][]string) (*Router, error) {
	def, err := NewPool(defaultTargets)
	if err != nil {
		return nil, err
	}
	r := &Router{
		def:       def,
		providers: make(map[string]*providerPool, len(providerTargets)),
		cooldown:  providerCooldown,
		attempt:   providerAttempt,
	}
	for provider, targets := range providerTargets {
		id := normalizeProvider(provider)
		if id == "" {
			return nil, fmt.Errorf("dnsup: empty provider id")
		}
		if id == providers.Automatic {
			return nil, fmt.Errorf("dnsup: provider id %q is reserved for the default pool", id)
		}
		pool, err := NewPool(targets)
		if err != nil {
			return nil, fmt.Errorf("dnsup: provider %q: %w", id, err)
		}
		r.providers[id] = &providerPool{pool: pool}
	}
	return r, nil
}

func normalizeProvider(provider string) string {
	return strings.ToLower(strings.TrimSpace(provider))
}

// lookup returns the normalized provider id and its dedicated pool, or nil
// when provider uses the default pool (empty, automatic, unset, or unknown).
func (r *Router) lookup(provider string) (string, *providerPool) {
	id := normalizeProvider(provider)
	if id == "" || id == providers.Automatic {
		return id, nil
	}
	return id, r.providers[id]
}

// DefaultUpstreams returns the target strings of the default pool.
func (r *Router) DefaultUpstreams() []string {
	return r.def.Upstreams()
}

// Providers returns the sorted ids of providers that have a dedicated pool.
func (r *Router) Providers() []string {
	out := make([]string, 0, len(r.providers))
	for id := range r.providers {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// ProviderUpstreams returns the target strings of a provider's pool, or nil
// when the provider has no dedicated pool.
func (r *Router) ProviderUpstreams(provider string) []string {
	pp := r.providers[normalizeProvider(provider)]
	if pp == nil {
		return nil
	}
	return pp.pool.Upstreams()
}

// PoolState reports how queries for provider are routed right now: PoolDefault
// when there is no dedicated pool, otherwise PoolDedicated or PoolFallback.
func (r *Router) PoolState(provider string) string {
	_, pp := r.lookup(provider)
	if pp == nil {
		return PoolDefault
	}
	return pp.state(time.Now())
}

// ActiveResolvers returns the display labels of the upstreams that queries for
// provider use right now: the provider pool while it is dedicated, otherwise
// the default pool (automatic, unset, disabled, or cooling-down providers).
func (r *Router) ActiveResolvers(provider string) []string {
	_, pp := r.lookup(provider)
	if pp != nil && pp.state(time.Now()) == PoolDedicated {
		return pp.pool.Hosts()
	}
	return r.def.Hosts()
}

// Exchange sends req to the pool configured for provider. Empty, automatic,
// unknown, and disabled providers use the default pool. A configured provider
// pool is tried first; when no upstream in it answers, the query falls back to
// the default pool and the provider pool is skipped for the cooldown period
// before it is probed again.
func (r *Router) Exchange(ctx context.Context, provider string, req *dns.Msg) (*dns.Msg, error) {
	id, pp := r.lookup(provider)
	if pp == nil {
		return r.def.Exchange(ctx, req)
	}
	if pp.state(time.Now()) == PoolDedicated {
		resp, err := pp.pool.exchangeWithAttempt(ctx, req, r.attempt)
		if err == nil {
			if pp.markUp() {
				log.Printf("DNS provider pool %q is answering again", id)
			}
			return resp, nil
		}
		if ctx.Err() != nil {
			// The caller went away; do not blame the provider pool for that.
			return nil, err
		}
		if pp.markDown(time.Now(), r.cooldown) {
			log.Printf("DNS provider pool %q unavailable (%v); falling back to the default pool for %s", id, err, r.cooldown)
		}
		resp, defErr := r.def.Exchange(ctx, req)
		if defErr == nil {
			return resp, nil
		}
		return nil, fmt.Errorf("provider %q pool: %v; default pool: %w", id, err, defErr)
	}
	// The provider pool failed recently: use the default pool directly.
	return r.def.Exchange(ctx, req)
}

func (pp *providerPool) state(now time.Time) string {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	if !pp.downUntil.IsZero() && now.Before(pp.downUntil) {
		return PoolFallback
	}
	return PoolDedicated
}

// markDown opens the circuit for one cooldown window and reports whether this
// call changed the state from available to unavailable.
func (pp *providerPool) markDown(now time.Time, cooldown time.Duration) bool {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	wasUp := pp.downUntil.IsZero() || !now.Before(pp.downUntil)
	pp.downUntil = now.Add(cooldown)
	return wasUp
}

// markUp clears the circuit and reports whether the pool was previously marked
// unavailable.
func (pp *providerPool) markUp() bool {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	wasDown := !pp.downUntil.IsZero()
	pp.downUntil = time.Time{}
	return wasDown
}

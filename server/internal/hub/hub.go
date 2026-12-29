// Package hub provides in-process fan-out for Server-Sent Events: live query
// events and rules-version updates.
package hub

import "sync"

const subscriberBuffer = 64

// Hub routes events to SSE subscribers. Query events are published under a
// profile key and an account key so both device-scoped and account-scoped
// streams receive them.
type Hub struct {
	mu       sync.RWMutex
	queries  map[string]map[chan []byte]struct{}
	rules    map[string]map[chan []byte]struct{}
}

func New() *Hub {
	return &Hub{
		queries: make(map[string]map[chan []byte]struct{}),
		rules:   make(map[string]map[chan []byte]struct{}),
	}
}

// SubscribeQueries registers one channel under all keys and returns it with a
// cancel function. Slow consumers lose events instead of blocking publishers;
// the dashboard re-syncs from the REST API after connecting.
func (h *Hub) SubscribeQueries(keys []string) (<-chan []byte, func()) {
	ch := make(chan []byte, subscriberBuffer)
	h.mu.Lock()
	for _, key := range keys {
		if key == "" {
			continue
		}
		set := h.queries[key]
		if set == nil {
			set = make(map[chan []byte]struct{})
			h.queries[key] = set
		}
		set[ch] = struct{}{}
	}
	h.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			for _, key := range keys {
				if set := h.queries[key]; set != nil {
					delete(set, ch)
					if len(set) == 0 {
						delete(h.queries, key)
					}
				}
			}
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

// PublishQuery sends data to every subscriber registered under any key,
// delivering at most once per subscriber even when it holds several keys.
func (h *Hub) PublishQuery(keys []string, data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := make(map[chan []byte]struct{})
	for _, key := range keys {
		for ch := range h.queries[key] {
			if _, ok := seen[ch]; ok {
				continue
			}
			seen[ch] = struct{}{}
			select {
			case ch <- data:
			default:
			}
		}
	}
}

// SubscribeRules subscribes to rules updates for one profile.
func (h *Hub) SubscribeRules(profileID string) (<-chan []byte, func()) {
	ch := make(chan []byte, subscriberBuffer)
	h.mu.Lock()
	set := h.rules[profileID]
	if set == nil {
		set = make(map[chan []byte]struct{})
		h.rules[profileID] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if set := h.rules[profileID]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.rules, profileID)
				}
			}
			h.mu.Unlock()
		})
	}
}

// PublishRules sends a rules update event to subscribers of one profile.
func (h *Hub) PublishRules(profileID string, data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.rules[profileID] {
		select {
		case ch <- data:
		default:
		}
	}
}

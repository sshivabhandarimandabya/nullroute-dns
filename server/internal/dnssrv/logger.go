// Package dnssrv contains the DNS evaluation engine, the async query logger,
// the RFC 8484 DoH handler, and an optional DNS-over-TLS listener.
package dnssrv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"nullroutedns/server/internal/hub"
	"nullroutedns/server/internal/store"
)

const (
	loggerBuffer   = 8192
	loggerBatch    = 200
	loggerInterval = 250 * time.Millisecond
)

// Logger batches query log writes and publishes live events to SSE clients.
type Logger struct {
	store   *store.Store
	hub     *hub.Hub
	ch      chan store.LogRecord
	done    chan struct{}
	closed  atomic.Bool
	dropped atomic.Int64
	wg      sync.WaitGroup
}

func NewLogger(st *store.Store, h *hub.Hub) *Logger {
	return &Logger{store: st, hub: h, ch: make(chan store.LogRecord, loggerBuffer), done: make(chan struct{})}
}

// Start runs the batch writer until ctx is canceled.
func (l *Logger) Start(ctx context.Context) {
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		defer close(l.done)
		batch := make([]store.LogRecord, 0, loggerBatch)
		ticker := time.NewTicker(loggerInterval)
		defer ticker.Stop()
		flush := func() {
			if len(batch) == 0 {
				return
			}
			// Copy so InsertLogs can fill IDs without aliasing the batch slice.
			toWrite := append([]store.LogRecord(nil), batch...)
			batch = batch[:0]
			if err := l.store.InsertLogs(toWrite); err != nil {
				log.Printf("query log write failed (%d entries): %v", len(toWrite), err)
				return
			}
			if l.hub == nil {
				return
			}
			for i := range toWrite {
				e := &toWrite[i]
				payload, err := json.Marshal(e.QueryEntry)
				if err != nil {
					continue
				}
				l.hub.PublishQuery([]string{"p:" + e.ProfileID, "a:" + e.AccountID}, payload)
			}
		}
		for {
			select {
			case <-ctx.Done():
				for {
					select {
					case rec := <-l.ch:
						batch = append(batch, rec)
						if len(batch) >= loggerBatch {
							flush()
						}
					default:
						flush()
						return
					}
				}
			case rec := <-l.ch:
				batch = append(batch, rec)
				if len(batch) >= loggerBatch {
					flush()
				}
			case <-ticker.C:
				flush()
			}
		}
	}()
}

// Record enqueues one query log. It never blocks the DNS path; if the buffer is
// full the record is dropped and counted.
func (l *Logger) Record(rec store.LogRecord) {
	if l.closed.Load() {
		return
	}
	if rec.EventID == "" {
		rec.EventID = newEventID(rec.TsNs)
	}
	if rec.Timestamp == 0 {
		rec.Timestamp = time.Now().Unix()
	}
	if rec.TsNs == 0 {
		rec.TsNs = time.Now().UnixNano()
	}
	select {
	case l.ch <- rec:
	default:
		l.dropped.Add(1)
	}
}

// Flush waits for the current buffer to be written. Useful for tests and
// graceful shutdown.
func (l *Logger) Flush() {
	if l.closed.Load() {
		return
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(l.ch) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Allow the worker to finish the current batch write.
	time.Sleep(loggerInterval + 30*time.Millisecond)
}

// Close stops accepting records, drains the buffer, and waits for the worker.
func (l *Logger) Close() {
	if !l.closed.CompareAndSwap(false, true) {
		return
	}
	l.wg.Wait()
}

// Dropped returns how many records were dropped due to a full buffer.
func (l *Logger) Dropped() int64 { return l.dropped.Load() }

func newEventID(tsNs int64) string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%d-%s", tsNs, hex.EncodeToString(b[:]))
}

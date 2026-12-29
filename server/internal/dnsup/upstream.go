// Package dnsup forwards allowed queries to configured upstream resolvers.
// Pool is one ordered set of upstream targets; Router selects a pool by DNS
// provider id and falls back to the default pool when a provider has no pool
// or its pool does not answer.
//
// Targets use URL-like forms:
//
//	udp://9.9.9.9:53            plain DNS over UDP (TCP retry on truncation)
//	tcp://9.9.9.9:53            plain DNS over TCP
//	tls://dns.quad9.net:853     DNS-over-TLS (SNI = host)
//	https://dns.quad9.net/dns-query  DNS-over-HTTPS (RFC 8484 POST)
//
// For full privacy, point UPSTREAM_DNS at your own recursive resolver
// (for example udp://unbound:53) so no third party sees query names.
package dnsup

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/miekg/dns"
)

type upstream struct {
	raw        string
	host       string // display label: host name/IP, plus a non-default port
	network    string // udp, tcp, tcp-tls, https
	addr       string
	serverName string
	dohURL     string
	httpClient *http.Client
}

type Pool struct {
	upstreams []*upstream
	attempt   time.Duration
}

// NewPool parses targets and returns a resolver pool that tries each upstream
// in order until one answers.
func NewPool(targets []string) (*Pool, error) {
	p := &Pool{attempt: 3500 * time.Millisecond}
	for _, raw := range targets {
		u, err := parseUpstream(raw)
		if err != nil {
			return nil, err
		}
		p.upstreams = append(p.upstreams, u)
	}
	if len(p.upstreams) == 0 {
		return nil, errors.New("dnsup: no upstream resolvers configured")
	}
	return p, nil
}

// Upstreams returns the configured target strings for startup logs.
func (p *Pool) Upstreams() []string {
	out := make([]string, 0, len(p.upstreams))
	for _, u := range p.upstreams {
		out = append(out, u.raw)
	}
	return out
}

// Hosts returns the display labels of the pool's upstreams, in order, without
// schemes, paths, or default ports; duplicates are removed.
func (p *Pool) Hosts() []string {
	seen := make(map[string]bool, len(p.upstreams))
	out := make([]string, 0, len(p.upstreams))
	for _, u := range p.upstreams {
		if u.host == "" || seen[u.host] {
			continue
		}
		seen[u.host] = true
		out = append(out, u.host)
	}
	return out
}

// hostLabel returns host with port kept only when it differs from the
// scheme's default, so two resolvers on one host stay distinguishable.
func hostLabel(host, port, defaultPort string) string {
	if port == "" || port == defaultPort {
		return host
	}
	return net.JoinHostPort(host, port)
}

func parseUpstream(raw string) (*upstream, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("dnsup: empty upstream target")
	}
	if !strings.Contains(raw, "://") {
		addr := raw
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "53")
		}
		host := raw
		if h, p, err := net.SplitHostPort(addr); err == nil {
			host = hostLabel(h, p, "53")
		}
		return &upstream{raw: raw, host: host, network: "udp", addr: addr}, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("dnsup: invalid upstream %q", raw)
	}
	switch u.Scheme {
	case "udp", "tcp":
		addr := u.Host
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "53")
		}
		return &upstream{raw: raw, host: hostLabel(u.Hostname(), u.Port(), "53"), network: u.Scheme, addr: addr}, nil
	case "tls":
		host := u.Host
		serverName := u.Query().Get("servername")
		if h, p, err := net.SplitHostPort(host); err == nil {
			host = net.JoinHostPort(h, p)
			if serverName == "" {
				serverName = h
			}
		} else {
			host = net.JoinHostPort(host, "853")
			if serverName == "" {
				serverName = u.Hostname()
			}
		}
		return &upstream{raw: raw, host: hostLabel(u.Hostname(), u.Port(), "853"), network: "tcp-tls", addr: host, serverName: serverName}, nil
	case "https":
		return &upstream{
			raw: raw, host: hostLabel(u.Hostname(), u.Port(), "443"), network: "https", dohURL: raw,
			httpClient: &http.Client{Timeout: 5 * time.Second},
		}, nil
	default:
		return nil, fmt.Errorf("dnsup: unsupported upstream scheme %q", u.Scheme)
	}
}

// Exchange sends req to the first upstream that answers. Each upstream gets up
// to p.attempt to respond. The request is copied and sanitized: EDNS Client
// Subnet is removed and the message ID randomized.
func (p *Pool) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	return p.exchangeWithAttempt(ctx, req, p.attempt)
}

// exchangeWithAttempt is Exchange with an explicit per-upstream attempt
// timeout. The router uses a shorter attempt for provider pools so a slow
// first upstream cannot starve the rest of the pool.
func (p *Pool) exchangeWithAttempt(ctx context.Context, req *dns.Msg, attempt time.Duration) (*dns.Msg, error) {
	sanitized := sanitize(req)
	var lastErr error
	for _, u := range p.upstreams {
		attemptCtx, cancel := context.WithTimeout(ctx, attempt)
		resp, err := u.exchange(attemptCtx, sanitized)
		cancel()
		if err == nil && resp != nil {
			resp.Id = req.Id
			return resp, nil
		}
		if err == nil {
			err = errors.New("empty response")
		}
		lastErr = fmt.Errorf("%s: %w", u.raw, err)
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no upstream resolver available")
	}
	return nil, lastErr
}

func sanitize(req *dns.Msg) *dns.Msg {
	m := req.Copy()
	m.Id = 0
	m.RecursionDesired = true
	if opt := m.IsEdns0(); opt != nil {
		kept := opt.Option[:0]
		for _, o := range opt.Option {
			if o.Option() == dns.EDNS0SUBNET {
				continue
			}
			kept = append(kept, o)
		}
		opt.Option = kept
		if opt.UDPSize() < 1232 {
			opt.SetUDPSize(1232)
		}
	}
	return m
}

func newID() uint16 {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0x4d21
	}
	return binary.BigEndian.Uint16(b[:])
}

func (u *upstream) exchange(ctx context.Context, msg *dns.Msg) (*dns.Msg, error) {
	if u.network == "https" {
		return u.exchangeDoH(ctx, msg)
	}
	q := msg.Copy()
	q.Id = newID()
	c := &dns.Client{Net: u.network, Timeout: 3 * time.Second}
	if u.network == "tcp-tls" {
		c.TLSConfig = &tls.Config{ServerName: u.serverName, MinVersion: tls.VersionTLS12}
	}
	resp, _, err := c.ExchangeContext(ctx, q, u.addr)
	if err != nil {
		return nil, err
	}
	if resp.Truncated && u.network == "udp" {
		// Retry over TCP when the UDP answer is truncated.
		tcpClient := &dns.Client{Net: "tcp", Timeout: 3 * time.Second}
		q2 := msg.Copy()
		q2.Id = newID()
		resp, _, err = tcpClient.ExchangeContext(ctx, q2, u.addr)
		if err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (u *upstream) exchangeDoH(ctx context.Context, msg *dns.Msg) (*dns.Msg, error) {
	q := msg.Copy()
	q.Id = 0
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.dohURL, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	res, err := u.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream DoH status %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 65536))
	if err != nil {
		return nil, err
	}
	out := new(dns.Msg)
	if err := out.Unpack(body); err != nil {
		return nil, err
	}
	return out, nil
}

package dnsup

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func aQuery(name string) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	return m
}

func answerA(t *testing.T, w dns.ResponseWriter, req *dns.Msg, ip string) {
	t.Helper()
	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.RecursionAvailable = true
	if len(req.Question) == 1 && req.Question[0].Qtype == dns.TypeA {
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
			A:   net.ParseIP(ip).To4(),
		})
	}
	_ = w.WriteMsg(resp)
}

func hasECS(req *dns.Msg) bool {
	if opt := req.IsEdns0(); opt != nil {
		for _, o := range opt.Option {
			if o.Option() == dns.EDNS0SUBNET {
				return true
			}
		}
	}
	return false
}

func TestParseUpstream(t *testing.T) {
	cases := []struct {
		raw, network, addr, sni, doh string
	}{
		{"9.9.9.9", "udp", "9.9.9.9:53", "", ""},
		{"9.9.9.9:5353", "udp", "9.9.9.9:5353", "", ""},
		{"udp://1.1.1.1", "udp", "1.1.1.1:53", "", ""},
		{"tcp://[2606:4700:4700::1111]:53", "tcp", "[2606:4700:4700::1111]:53", "", ""},
		{"tls://dns.quad9.net", "tcp-tls", "dns.quad9.net:853", "dns.quad9.net", ""},
		{"tls://dns.quad9.net:8853", "tcp-tls", "dns.quad9.net:8853", "dns.quad9.net", ""},
		{"tls://1.1.1.1?servername=cloudflare-dns.com", "tcp-tls", "1.1.1.1:853", "cloudflare-dns.com", ""},
		{"https://dns.quad9.net/dns-query", "https", "", "", "https://dns.quad9.net/dns-query"},
	}
	for _, tc := range cases {
		u, err := parseUpstream(tc.raw)
		if err != nil {
			t.Errorf("parseUpstream(%q): %v", tc.raw, err)
			continue
		}
		if u.network != tc.network || u.addr != tc.addr || u.serverName != tc.sni || u.dohURL != tc.doh {
			t.Errorf("parseUpstream(%q) = %+v", tc.raw, u)
		}
	}
	for _, raw := range []string{"", "ftp://example.com", "https://", "tls://"} {
		if _, err := parseUpstream(raw); err == nil {
			t.Errorf("parseUpstream(%q) should fail", raw)
		}
	}
	if _, err := NewPool(nil); err == nil {
		t.Fatal("empty pool must fail")
	}
}

func TestUDPExchangeSanitizesAndRoutesTCPFallback(t *testing.T) {
	// Bind TCP first, then UDP on the same port so a truncated UDP reply can be
	// retried over TCP against the same upstream target.
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind TCP listener: %v", err)
	}
	addr := tcpLn.Addr().String()
	udpPC, err := net.ListenPacket("udp", addr)
	if err != nil {
		tcpLn.Close()
		t.Skipf("cannot bind UDP on %s: %v", addr, err)
	}
	var udpSawECS, tcpSawECS atomic.Bool
	udpSrv := &dns.Server{PacketConn: udpPC, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		if hasECS(req) {
			udpSawECS.Store(true)
		}
		resp := new(dns.Msg)
		resp.SetReply(req)
		resp.Truncated = true // force the pool to retry over TCP
		_ = w.WriteMsg(resp)
	})}
	tcpSrv := &dns.Server{Listener: tcpLn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		if hasECS(req) {
			tcpSawECS.Store(true)
		}
		answerA(t, w, req, "93.184.216.34")
	})}
	go func() { _ = udpSrv.ActivateAndServe() }()
	go func() { _ = tcpSrv.ActivateAndServe() }()
	t.Cleanup(func() { _ = udpSrv.Shutdown(); _ = tcpSrv.Shutdown() })

	// Wait for both test servers to accept queries.
	pool, err := NewPool([]string{"udp://" + addr})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var errLast error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req := aQuery("example.org")
		req.SetEdns0(1232, false)
		req.IsEdns0().Option = append(req.IsEdns0().Option, &dns.EDNS0_SUBNET{Code: dns.EDNS0SUBNET, Family: 1, SourceNetmask: 24, Address: net.ParseIP("203.0.113.5").To4()})
		req.Id = 0x1234
		resp, err := pool.Exchange(ctx, req)
		cancel()
		if err == nil {
			if resp.Id != 0x1234 {
				t.Fatalf("response id = %#x, want 0x1234", resp.Id)
			}
			if len(resp.Answer) != 1 {
				t.Fatalf("answers = %d", len(resp.Answer))
			}
			if a, ok := resp.Answer[0].(*dns.A); !ok || a.A.String() != "93.184.216.34" {
				t.Fatalf("unexpected answer %v", resp.Answer[0])
			}
			break
		}
		errLast = err
		if time.Now().After(deadline) {
			t.Fatalf("exchange failed: %v", errLast)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if udpSawECS.Load() || tcpSawECS.Load() {
		t.Fatal("EDNS Client Subnet was forwarded upstream")
	}
	if udpSrv == nil || tcpSrv == nil {
		t.Fatal("servers not started")
	}
}

func TestFailoverAndTimeout(t *testing.T) {
	goodPC, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: goodPC, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		answerA(t, w, req, "198.51.100.7")
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })

	// Reserve a port and close it so the first upstream refuses connections.
	deadPC, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadPC.LocalAddr().String()
	_ = deadPC.Close()

	pool, err := NewPool([]string{"udp://" + deadAddr, "udp://" + goodPC.LocalAddr().String()})
	if err != nil {
		t.Fatal(err)
	}
	if got := pool.Upstreams(); len(got) != 2 {
		t.Fatalf("Upstreams = %v", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		resp, err := pool.Exchange(ctx, aQuery("failover.example"))
		cancel()
		if err == nil {
			if len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "198.51.100.7" {
				t.Fatalf("unexpected failover answer: %v", resp.Answer)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("failover exchange failed: %v", err)
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Every upstream dead -> error, not a hang.
	allDead, _ := NewPool([]string{"udp://" + deadAddr})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := allDead.Exchange(ctx, aQuery("dead.example")); err == nil {
		t.Fatal("expected error when all upstreams are down")
	}
}

func TestDoHUpstream(t *testing.T) {
	var sawECS atomic.Bool
	var gotPath, gotCT atomic.Value
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath.Store(r.URL.Path)
		gotCT.Store(r.Header.Get("Content-Type"))
		if r.Method != http.MethodPost {
			http.Error(w, "bad method", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read", http.StatusBadRequest)
			return
		}
		req := new(dns.Msg)
		if err := req.Unpack(body); err != nil {
			http.Error(w, "bad dns message", http.StatusBadRequest)
			return
		}
		if hasECS(req) {
			sawECS.Store(true)
		}
		resp := new(dns.Msg)
		resp.SetReply(req)
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
			A:   net.ParseIP("192.0.2.55").To4(),
		})
		wire, _ := resp.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(wire)
	}))
	defer upstream.Close()

	pool, err := NewPool([]string{upstream.URL + "/dns-query"})
	if err != nil {
		t.Fatal(err)
	}
	// Trust the test server's self-signed certificate.
	pool.upstreams[0].httpClient = upstream.Client()
	req := aQuery("doh.example")
	req.SetEdns0(1232, false)
	resp, err := pool.Exchange(context.Background(), req)
	if err != nil {
		t.Fatalf("DoH exchange: %v", err)
	}
	if len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "192.0.2.55" {
		t.Fatalf("unexpected DoH answer: %v", resp.Answer)
	}
	if sawECS.Load() {
		t.Fatal("ECS leaked to DoH upstream")
	}
	if gotPath.Load() != "/dns-query" || gotCT.Load() != "application/dns-message" {
		t.Fatalf("upstream request path=%v ct=%v", gotPath.Load(), gotCT.Load())
	}

	// HTTP error statuses become exchange errors.
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer bad.Close()
	badPool, _ := NewPool([]string{bad.URL})
	badPool.upstreams[0].httpClient = bad.Client()
	if _, err := badPool.Exchange(context.Background(), aQuery("x.example")); err == nil {
		t.Fatal("expected error on upstream HTTP 502")
	}
	// Plain-HTTP DoH upstreams are rejected: encrypted DoH is a hard requirement.
	if _, err := NewPool([]string{"http://127.0.0.1:8053/dns-query"}); err == nil {
		t.Fatal("http:// DoH upstream must be rejected")
	}
}

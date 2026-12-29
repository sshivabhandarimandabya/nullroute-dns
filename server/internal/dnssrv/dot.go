package dnssrv

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// ProfileFromSNI extracts "<profile>" from "<profile>.<suffix>".
func ProfileFromSNI(sni, suffix string) string {
	sni = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(sni)), ".")
	suffix = strings.Trim(strings.ToLower(strings.TrimSpace(suffix)), ".")
	if sni == "" || suffix == "" {
		return ""
	}
	if !strings.HasSuffix(sni, "."+suffix) {
		return ""
	}
	profile := strings.TrimSuffix(sni, "."+suffix)
	if strings.Contains(profile, ".") || !isProfileID(profile) {
		return ""
	}
	return profile
}

// ServeDoT runs a DNS-over-TLS listener until ctx is canceled. Clients select
// a profile through SNI: <profile>.<suffix> must resolve to this host and the
// certificate must cover *.suffix.
func (e *Engine) ServeDoT(ctx context.Context, listen, certFile, keyFile, suffix string) error {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("load DoT certificate: %w", err)
	}
	ln, err := tls.Listen("tcp", listen, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		return fmt.Errorf("listen DoT %s: %w", listen, err)
	}
	log.Printf("DNS-over-TLS listening on %s (SNI <profile>.%s)", listen, strings.Trim(suffix, "."))

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			log.Printf("DoT accept error: %v", err)
			continue
		}
		go e.serveDoTConn(ctx, conn, suffix)
	}
}

func (e *Engine) serveDoTConn(ctx context.Context, conn net.Conn, suffix string) {
	defer conn.Close()
	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		return
	}
	_ = tlsConn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return
	}
	profile := ProfileFromSNI(tlsConn.ConnectionState().ServerName, suffix)
	if profile == "" {
		return
	}
	dc := &dns.Conn{Conn: tlsConn, UDPSize: 1232}
	for {
		_ = tlsConn.SetDeadline(time.Now().Add(30 * time.Second))
		msg, err := dc.ReadMsg()
		if err != nil {
			return
		}
		resp := e.Handle(ctx, profile, msg, "dot")
		if resp == nil {
			continue
		}
		if err := dc.WriteMsg(resp); err != nil {
			return
		}
	}
}

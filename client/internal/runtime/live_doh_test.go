package runtime

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/nextdns/nextdns/resolver/endpoint"

	"nullroutedns/client/internal/core"
)

// Live network test of the full DoH chain through the dynamic provider and
// manager wiring. Run manually: NULLROUTE_LIVE_PROFILE=<id> go test -run Live.
func TestLiveDoHChain(t *testing.T) {
	profile := os.Getenv("NULLROUTE_LIVE_PROFILE")
	if profile == "" {
		t.Skip("set NULLROUTE_LIVE_PROFILE to run")
	}

	_, hostname, path, err := BuildDoHTarget(core.DefaultDoHServer, profile)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := resolveBootstrapIPs(context.Background(), hostname)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("bootstrap IPs for %s: %v", hostname, ips)

	ep := &endpoint.DOHEndpoint{Hostname: hostname, Path: path, Bootstrap: ips}
	mgr := newEndpointManager(ep, endpoint.StaticProvider([]endpoint.Endpoint{ep}), newFallbackDNSProvider(runtime.GOOS, discoverDNSServers))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := testEndpointDomain(ctx, ep, dohProbeDomain); err != nil {
		t.Fatalf("DoH probe failed: %v", err)
	}
	if err := mgr.Test(ctx); err != nil {
		t.Fatalf("manager test failed: %v", err)
	}
}

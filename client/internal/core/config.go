package core

var (
	// DefaultDoHServer and DefaultAPIServer can be overridden at build time:
	//   -ldflags "-X nullroutedns/client/internal/core.DefaultDoHServer=https://dns.example.com"
	DefaultDoHServer = "https://dns.nullroute.example"
	DefaultAPIServer = "https://nullroute.example"
)

const (
	ServiceName = "nullroutedns"

	LocalDNSIP     = "127.0.0.1"
	LocalDNSAddr   = LocalDNSIP + ":53"
	LocalDNSAddrV6 = "[::1]:53"

	// ProbeDomain is resolved to check that a DNS path answers at all. It is
	// IANA-reserved, so no filter list blocks it and no provider branding leaks
	// into the lookup.
	ProbeDomain = "example.com"
)

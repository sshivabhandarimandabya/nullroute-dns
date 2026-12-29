// Package providers defines the DNS provider ids shared by the policy API,
// server configuration, and upstream router.
package providers

import "strings"

const (
	Automatic   = "automatic"
	Privacy     = "privacy"
	Security    = "security"
	Performance = "performance"
	Filtering   = "filtering"
)

// PoolIDs lists the providers that can have their own upstream pool, in
// display order. Automatic always uses the default pool.
var PoolIDs = [...]string{Privacy, Security, Performance, Filtering}

// EnvVar returns the environment variable that configures a provider's pool.
func EnvVar(id string) string {
	return "UPSTREAM_DNS_" + strings.ToUpper(id)
}

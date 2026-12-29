//go:build linux

package core

import "strings"

const (
	managedResolvMarker = "Managed by NullRouteDNS"
	managedConfigMarker = "# NullRouteDNS"
)

type linuxDNSPaths struct {
	ResolvConf         string
	ResolvNullRouteBak string
	ResolvNextDNSBak   string
	ResolvedDropIn     string
	NMNullRouteConf    string
	NMNextDNSConf      string
	ResolvconfHead     string
	ResolvconfHeadBak  string
	ConnmanMainConf    string
	ConnmanMainConfBak string
	DhclientConfs      []string
}

func defaultLinuxDNSPaths() linuxDNSPaths {
	return linuxDNSPaths{
		ResolvConf:         "/etc/resolv.conf",
		ResolvNullRouteBak: "/etc/resolv.conf.nullroutedns.bak",
		ResolvNextDNSBak:   "/etc/resolv.conf.nextdns-bak",
		ResolvedDropIn:     "/etc/systemd/resolved.conf.d/nullroutedns.conf",
		NMNullRouteConf:    "/etc/NetworkManager/conf.d/nullroutedns.conf",
		NMNextDNSConf:      "/etc/NetworkManager/conf.d/nextdns.conf",
		ResolvconfHead:     "/etc/resolvconf/resolv.conf.d/head",
		ResolvconfHeadBak:  "/etc/resolvconf/resolv.conf.d/head.nullroutedns.bak",
		ConnmanMainConf:    "/etc/connman/main.conf",
		ConnmanMainConfBak: "/etc/connman/main.conf.nullroutedns.bak",
		DhclientConfs:      []string{"/etc/dhcp/dhclient.conf", "/etc/dhclient.conf"},
	}
}

var linuxDNSPathsVar = defaultLinuxDNSPaths()

func linuxDNSPathsActive() linuxDNSPaths {
	return linuxDNSPathsVar
}

// SwapLinuxDNSPaths overrides Linux DNS paths for tests and returns a restore func.
func SwapLinuxDNSPaths(paths linuxDNSPaths) func() {
	old := linuxDNSPathsVar
	linuxDNSPathsVar = paths
	return func() {
		linuxDNSPathsVar = old
	}
}

func trimLine(line string) string {
	return strings.TrimSpace(line)
}

func containsLine(data []byte, want string) bool {
	for _, line := range splitLines(data) {
		if trimLine(line) == want {
			return true
		}
	}
	return false
}

func splitLines(data []byte) []string {
	text := string(data)
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

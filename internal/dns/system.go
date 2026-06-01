package dns

import (
	"context"
	"net/netip"
)

type SystemDNSDiscovery func(context.Context) ([]string, error)

func uniqueValidDNSServers(servers []string) []string {
	result := make([]string, 0, len(servers))
	seen := make(map[string]bool)
	for _, server := range servers {
		addr, err := netip.ParseAddr(server)
		if err != nil || !usableDNSServerAddr(addr) || seen[addr.String()] {
			continue
		}
		seen[addr.String()] = true
		result = append(result, addr.String())
	}
	return result
}

func usableDNSServerAddr(addr netip.Addr) bool {
	return addr.IsValid() && !addr.IsLoopback() && !addr.IsUnspecified() && !addr.IsMulticast()
}

//go:build linux

package dns

import (
	"awg-proxy/internal/platform"
	"context"
	"fmt"
	"os"
	"strings"
)

func NewPlatformSystemDNSDiscovery(_ platform.CommandRunner) SystemDNSDiscovery {
	return func(ctx context.Context) ([]string, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out, err := os.ReadFile("/etc/resolv.conf")
		if err != nil {
			return nil, fmt.Errorf("discover system DNS servers: %w", err)
		}
		return parseResolvConfDNSServers(string(out)), nil
	}
}

func parseResolvConfDNSServers(out string) []string {
	servers := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if idx := strings.IndexAny(line, "#;"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "nameserver" {
			servers = append(servers, fields[1])
		}
	}
	return uniqueValidDNSServers(servers)
}

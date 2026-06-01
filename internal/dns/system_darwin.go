//go:build darwin

package dns

import (
	"awg-proxy/internal/platform"
	"context"
	"fmt"
	"strings"
)

func NewPlatformSystemDNSDiscovery(runner platform.CommandRunner) SystemDNSDiscovery {
	return func(ctx context.Context) ([]string, error) {
		out, err := runner.Output(ctx, "scutil", "--dns")
		if err != nil {
			return nil, fmt.Errorf("discover system DNS servers: %w", err)
		}
		return parseDarwinSystemDNSServers(string(out)), nil
	}
}

func parseDarwinSystemDNSServers(out string) []string {
	servers := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		_, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.Contains(line, "nameserver[") {
			continue
		}
		servers = append(servers, strings.TrimSpace(value))
	}
	return uniqueValidDNSServers(servers)
}

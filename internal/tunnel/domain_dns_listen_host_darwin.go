//go:build darwin

package tunnel

import (
	"awg-proxy/internal/platform"
	"context"
	"fmt"
	"net"
)

func prepareDomainDNSListenHost(ctx context.Context, host string, cleanup *CleanupStack) error {
	if host == "127.0.0.1" || loopbackHostIsAssigned(host) {
		return nil
	}

	runner := platform.ExecRunner{}
	if err := runner.Run(ctx, "ifconfig", "lo0", "alias", host); err != nil {
		return fmt.Errorf("add loopback alias %s: %w", host, err)
	}
	cleanup.Add("delete loopback alias "+host, func() error {
		if err := runner.Run(context.Background(), "ifconfig", "lo0", "-alias", host); err != nil {
			return fmt.Errorf("delete loopback alias %s: %w", host, err)
		}
		return nil
	})
	return nil
}

func loopbackHostIsAssigned(host string) bool {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.String() == host {
				return true
			}
		}
	}
	return false
}

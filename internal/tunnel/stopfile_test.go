package tunnel

import (
	dnsruntime "awg-proxy/internal/dns"
	"awg-proxy/internal/routing"
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type netipAddr = netip.Addr

type stubDevice struct {
	name string
}

func (d stubDevice) Name() string { return d.name }

func (d stubDevice) Up(string) error { return nil }

func (d stubDevice) Close() error { return nil }

type stubDeviceFactory struct {
	create func(name string, mtu int, verbose bool) (Device, error)
}

func (f stubDeviceFactory) Create(name string, mtu int, verbose bool) (Device, error) {
	return f.create(name, mtu, verbose)
}

type stubRouteManager struct {
	onApply func()
}

func (m stubRouteManager) ConfigureInterface(ctx context.Context, ifName string, addr netip.Prefix, mtu int) error {
	return ctx.Err()
}

func (m stubRouteManager) DefaultRoute(ctx context.Context) (routing.DefaultRoute, error) {
	return routing.DefaultRoute{Gateway: netip.MustParseAddr("192.0.2.1"), Device: "en0"}, ctx.Err()
}

func (m stubRouteManager) Apply(ctx context.Context, ifName string, plan routing.Plan, defaultRoute routing.DefaultRoute, cleanup routing.Cleanup) error {
	if m.onApply != nil {
		m.onApply()
	}
	cleanup.Add("routes", func() error { return nil })
	return ctx.Err()
}

type stubDNSManager struct{}

func (stubDNSManager) Apply(ctx context.Context, _ []string, _ dnsruntime.Cleanup) error {
	return ctx.Err()
}

func TestRunReturnsEarlyWhenStopFileAppears(t *testing.T) {
	dir := t.TempDir()
	stopFile := filepath.Join(dir, "stop")

	deps := Deps{
		DeviceFactory: stubDeviceFactory{
			create: func(name string, _ int, _ bool) (Device, error) {
				return stubDevice{name: name}, nil
			},
		},
		RouteManager: stubRouteManager{
			onApply: func() {
				time.Sleep(50 * time.Millisecond)
				_ = os.WriteFile(stopFile, []byte("stop\n"), 0o600)
			},
		},
		DNSManager: stubDNSManager{},
		Lookup: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("203.0.113.10")}, nil
		},
		SystemDNS: func(context.Context) ([]string, error) {
			return nil, nil
		},
		Wait: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}

	opts := Options{ConfigPath: "unused", StopFile: stopFile}
	cfg := validTunnelConfig()

	done := make(chan struct{})
	go func() {
		_ = RunWithDeps(context.Background(), cfg, opts, deps)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("Run did not return within 3 seconds after stop file appeared")
	}
}

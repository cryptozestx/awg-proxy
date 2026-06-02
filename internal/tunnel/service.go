package tunnel

import (
	"awg-proxy/internal/config"
	dnsruntime "awg-proxy/internal/dns"
	"awg-proxy/internal/platform"
	"awg-proxy/internal/routing"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const endpointLookupTimeout = 10 * time.Second

var domainDNSListenHosts = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4"}

type Options struct {
	ConfigPath string
	RulesPath  string
	DryRun     bool
	NoDNS      bool
	Verbose    bool
	// StopFile, if non-empty, is a path the tunnel polls at 1-second
	// intervals. When the file appears, the tunnel triggers its normal
	// cleanup path and exits. Used by the GUI which cannot SIGINT a
	// root-owned process. Has no effect when empty.
	StopFile string
}

type Deps struct {
	DeviceFactory               DeviceFactory
	RouteManager                routing.Manager
	DNSManager                  dnsruntime.Manager
	DomainRuntimeFactory        func() dnsruntime.DomainBypassRuntime
	DynamicRoutesFactory        routing.DynamicBypassRouteFactory
	DomainDNSListenHostPreparer func(context.Context, string, *CleanupStack) error
	Lookup                      func(string) ([]netip.Addr, error)
	SystemDNS                   dnsruntime.SystemDNSDiscovery
	Wait                        func(context.Context) error
}

type DryRunRecorder interface {
	RecordDryRun(string)
}

func Run(cfg *config.AWGConfig, opts Options) error {
	ctx := context.Background()
	if opts.DryRun {
		runner := platform.NewDryRunRunnerWithOutput(platform.ExecRunner{})
		deps := Deps{
			DeviceFactory: dryRunDeviceFactory{Recorder: runner},
			RouteManager: dryRunRouteManager{
				RouteManager: routing.NewPlatformManager(runner),
				Recorder:     runner,
				Fallback:     dryRunDefaultRouteFallback(),
			},
			DNSManager: dryRunDNSManager{Recorder: runner},
			Lookup:     netipLookup,
			SystemDNS:  dnsruntime.NewPlatformSystemDNSDiscovery(runner),
			Wait: func(context.Context) error {
				return nil
			},
		}
		err := RunWithDeps(ctx, cfg, opts, deps)
		printDryRunPlan(runner.Commands())
		return err
	}

	deps := Deps{
		DeviceFactory: AWGDeviceFactory{},
		RouteManager:  routing.NewPlatformManager(platform.ExecRunner{}),
		DNSManager:    dnsruntime.NewPlatformManager(platform.ExecRunner{}),
		Lookup:        netipLookup,
		SystemDNS:     dnsruntime.NewPlatformSystemDNSDiscovery(platform.ExecRunner{}),
		Wait:          waitForSignal,
	}
	return RunWithDeps(ctx, cfg, opts, deps)
}

func RunWithDeps(ctx context.Context, cfg *config.AWGConfig, opts Options, deps Deps) (retErr error) {
	if ctx == nil {
		return fmt.Errorf("tunnel context is nil")
	}
	if opts.DryRun {
		recorder := dryRunRecorderFromDeps(deps)
		switch deps.DeviceFactory.(type) {
		case dryRunDeviceFactory, *dryRunDeviceFactory:
		default:
			deps.DeviceFactory = dryRunDeviceFactory{}
		}
		if deps.RouteManager != nil {
			switch deps.RouteManager.(type) {
			case dryRunRouteManager, *dryRunRouteManager:
			default:
				deps.RouteManager = dryRunRouteManager{
					RouteManager: deps.RouteManager,
					Fallback:     dryRunDefaultRouteFallback(),
				}
			}
		}
		if !opts.NoDNS {
			switch deps.DNSManager.(type) {
			case dryRunDNSManager, *dryRunDNSManager:
			default:
				deps.DNSManager = dryRunDNSManager{}
			}
		}
		deps.Wait = func(context.Context) error {
			return nil
		}
		deps.DomainRuntimeFactory = func() dnsruntime.DomainBypassRuntime {
			return dryRunDomainBypassRuntime{Recorder: recorder}
		}
		deps.DomainDNSListenHostPreparer = func(ctx context.Context, host string, cleanup *CleanupStack) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if host == "127.0.0.1" {
				return nil
			}
			if recorder != nil {
				recorder.RecordDryRun("add loopback alias " + host)
			}
			cleanup.Add("delete loopback alias "+host, func() error {
				if recorder != nil {
					recorder.RecordDryRun("delete loopback alias " + host)
				}
				return nil
			})
			return nil
		}
		deps.DynamicRoutesFactory = func(routing.DefaultRoute) routing.DynamicBypassRoutes {
			return dryRunDynamicBypassRoutes{Recorder: recorder}
		}
	} else if deps.DeviceFactory == nil {
		return fmt.Errorf("tunnel dependency DeviceFactory is nil")
	}
	if deps.RouteManager == nil {
		return fmt.Errorf("tunnel dependency RouteManager is nil")
	}
	if !opts.NoDNS && deps.DNSManager == nil {
		return fmt.Errorf("tunnel dependency DNSManager is nil")
	}
	if deps.Lookup == nil {
		return fmt.Errorf("tunnel dependency Lookup is nil")
	}
	if deps.SystemDNS == nil {
		deps.SystemDNS = func(context.Context) ([]string, error) {
			return nil, nil
		}
	}
	if deps.Wait == nil {
		return fmt.Errorf("tunnel dependency Wait is nil")
	}
	if deps.DomainRuntimeFactory == nil {
		deps.DomainRuntimeFactory = dnsruntime.NewDomainBypassRuntime
	}
	if deps.DynamicRoutesFactory == nil {
		deps.DynamicRoutesFactory = routing.NewPlatformDynamicBypassRoutes
	}
	if deps.DomainDNSListenHostPreparer == nil {
		deps.DomainDNSListenHostPreparer = prepareDomainDNSListenHost
	}

	tcfg, err := ValidateConfig(cfg)
	if err != nil {
		return err
	}
	logTunnelProgress(opts, "Tunnel config validated: interface %s, endpoint %s:%d.", tcfg.InterfaceIPv4, tcfg.EndpointHost, tcfg.EndpointPort)

	logTunnelProgress(opts, "Resolving endpoint %s...", tcfg.EndpointHost)
	endpoint, err := ResolveEndpointIPv4(tcfg.EndpointHost, tcfg.EndpointPort, deps.Lookup)
	if err != nil {
		return err
	}
	logTunnelProgress(opts, "Endpoint resolved: %s.", endpoint)

	dnsServers := cfg.Interface.DNS
	if !opts.NoDNS {
		logTunnelProgress(opts, "Validating DNS servers...")
		dnsServers, err = tunnelDNSServers(cfg.Interface.DNS)
		if err != nil {
			return err
		}
		logTunnelProgress(opts, "DNS servers validated: %s.", strings.Join(dnsServers, ", "))
	} else {
		logTunnelProgress(opts, "DNS changes disabled.")
	}

	rules, err := LoadRules(opts.RulesPath)
	if err != nil {
		return err
	}
	if opts.NoDNS && rules.HasDomainRules() {
		return fmt.Errorf("domain bypass rules require tunnel DNS control; remove --no-dns or remove exclude_domain rules")
	}
	systemDNSServers := []string(nil)
	if rules.HasDomainRules() && !opts.NoDNS {
		discovered, err := deps.SystemDNS(ctx)
		if err != nil {
			return err
		}
		systemDNSServers = tunnelDNSCandidates(discovered)
		if len(systemDNSServers) > 0 {
			logTunnelProgress(opts, "System DNS for domain bypass: %s.", strings.Join(systemDNSServers, ", "))
		} else {
			logTunnelProgress(opts, "System DNS discovery returned no usable servers; domain bypass DNS will use tunnel DNS.")
		}
	}

	mtu := cfg.Interface.MTU
	if mtu <= 0 {
		mtu = 1420
	}
	logTunnelProgress(opts, "Using MTU %d.", mtu)

	cleanup := NewCleanupStack()
	defer func() {
		if err := cleanup.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "cleanup failed: %v\n", err)
			retErr = errors.Join(retErr, err)
		}
	}()

	stopCtx, stopCancel := context.WithCancel(ctx)
	defer stopCancel()
	if opts.StopFile != "" {
		go watchStopFile(stopCtx, opts.StopFile, stopCancel)
	}

	logTunnelProgress(opts, "Discovering default route...")
	defaultRoute, err := deps.RouteManager.DefaultRoute(ctx)
	if err != nil {
		return err
	}
	logTunnelProgress(opts, "Default route: gateway %s dev %s.", defaultRoute.Gateway, defaultRoute.Device)

	planRules := rulesWithSystemDNSBypass(rules, systemDNSServers)
	plan := routing.BuildTunnelPlan(endpoint, planRules)
	if rules.HasDomainRules() {
		dynamicRoutes := staticAwareDynamicBypassRoutes{
			DynamicBypassRoutes: deps.DynamicRoutesFactory(defaultRoute),
			staticBypassCIDRs:   plan.StaticBypassCIDRs,
		}
		cleanup.Add("delete dynamic domain bypass routes", dynamicRoutes.Close)
		runtime := deps.DomainRuntimeFactory()
		tunnelUpstreams := dnsUpstreams(dnsServers)
		bypassUpstreams := dnsUpstreams(systemDNSServers)
		if len(bypassUpstreams) == 0 {
			bypassUpstreams = append([]string(nil), tunnelUpstreams...)
		}
		domainDNSHost, err := startDomainRuntime(ctx, runtime, deps.DomainDNSListenHostPreparer, cleanup, dnsruntime.DomainBypassConfig{
			TunnelUpstreams: tunnelUpstreams,
			BypassUpstreams: bypassUpstreams,
			Rules:           rules.DNSDomainRules(),
			Routes:          dynamicRoutes,
		})
		if err != nil {
			return err
		}
		cleanup.Add("stop domain bypass DNS runtime", runtime.Close)
		dnsServers = []string{domainDNSHost}
	}

	logTunnelProgress(opts, "Creating native TUN device %s...", defaultTunnelName())
	dev, err := deps.DeviceFactory.Create(defaultTunnelName(), mtu, opts.Verbose)
	if err != nil {
		return fmt.Errorf("create tunnel device: %w", err)
	}
	cleanup.Add("close tunnel device", dev.Close)
	logTunnelProgress(opts, "Created native TUN device %s.", dev.Name())

	logTunnelProgress(opts, "Configuring interface %s...", dev.Name())
	if err := deps.RouteManager.ConfigureInterface(ctx, dev.Name(), tcfg.InterfaceIPv4, mtu); err != nil {
		return err
	}
	logTunnelProgress(opts, "Interface %s configured.", dev.Name())

	logTunnelProgress(opts, "Building resolved AmneziaWG config...")
	uapi, err := BuildResolvedUAPI(cfg, endpoint)
	if err != nil {
		return err
	}
	logTunnelProgress(opts, "Starting AmneziaWG device...")
	if err := dev.Up(uapi); err != nil {
		return err
	}
	logTunnelProgress(opts, "AmneziaWG device started.")

	logTunnelProgress(opts, "Applying tunnel routes...")
	if err := deps.RouteManager.Apply(ctx, dev.Name(), plan, defaultRoute, cleanup); err != nil {
		return err
	}
	logTunnelProgress(opts, "Tunnel routes applied.")

	if !opts.NoDNS {
		logTunnelProgress(opts, "Applying DNS settings...")
		if err := deps.DNSManager.Apply(ctx, dnsServers, cleanup); err != nil {
			return err
		}
		logTunnelProgress(opts, "DNS settings applied.")
	}

	logTunnelProgress(opts, "Tunnel is up. Press Ctrl+C to stop.")
	return deps.Wait(stopCtx)
}

func startDomainRuntime(ctx context.Context, runtime dnsruntime.DomainBypassRuntime, prepareHost func(context.Context, string, *CleanupStack) error, cleanup *CleanupStack, config dnsruntime.DomainBypassConfig) (string, error) {
	var addrInUseErrs []error
	for _, host := range domainDNSListenHosts {
		if prepareHost != nil && host != "127.0.0.1" {
			if err := prepareHost(ctx, host, cleanup); err != nil {
				return "", err
			}
		}
		attempt := config
		attempt.ListenAddr = net.JoinHostPort(host, "53")
		if err := runtime.Start(ctx, attempt); err != nil {
			if errors.Is(err, syscall.EADDRINUSE) {
				addrInUseErrs = append(addrInUseErrs, err)
				continue
			}
			return "", err
		}
		return host, nil
	}
	return "", errors.Join(addrInUseErrs...)
}

type staticAwareDynamicBypassRoutes struct {
	routing.DynamicBypassRoutes
	staticBypassCIDRs []netip.Prefix
}

func (r staticAwareDynamicBypassRoutes) AddBypassRoute(ctx context.Context, prefix netip.Prefix, reason string, ttl time.Duration) error {
	for _, staticPrefix := range r.staticBypassCIDRs {
		if staticPrefix.Contains(prefix.Addr()) {
			return nil
		}
	}
	return r.DynamicBypassRoutes.AddBypassRoute(ctx, prefix, reason, ttl)
}

func waitForSignal(ctx context.Context) error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-signals:
		return nil
	}
}

// watchStopFile polls stopPath every second. When the file appears, it
// cancels ctx so deps.Wait returns and the deferred cleanup stack runs.
// The function does not delete the file; the GUI removes it after the
// worker has exited.
func watchStopFile(ctx context.Context, stopPath string, onStop context.CancelFunc) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := os.Stat(stopPath); err == nil {
				onStop()
				return
			}
		}
	}
}

func netipLookup(host string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(context.Background(), endpointLookupTimeout)
	defer cancel()
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func logTunnelProgress(opts Options, format string, args ...any) {
	if opts.DryRun {
		return
	}
	fmt.Printf("[awg-proxy] "+format+"\n", args...)
}

func rulesWithSystemDNSBypass(rules Rules, servers []string) Rules {
	result := Rules{
		StaticBypass: rules.StaticBypassCIDRs(),
		DomainRules:  rules.DNSDomainRules(),
	}
	seen := make(map[netip.Prefix]bool)
	for _, prefix := range result.StaticBypass {
		seen[prefix] = true
	}
	for _, server := range servers {
		addr, err := netip.ParseAddr(server)
		if err != nil || !addr.Is4() {
			continue
		}
		prefix := netip.PrefixFrom(addr, 32)
		if seen[prefix] {
			continue
		}
		seen[prefix] = true
		result.StaticBypass = append(result.StaticBypass, prefix)
	}
	return result
}

func tunnelDNSCandidates(servers []string) []string {
	result := make([]string, 0, len(servers))
	seen := make(map[string]bool)
	for _, server := range servers {
		server = strings.TrimSpace(server)
		addr, err := netip.ParseAddr(server)
		if err != nil || !addr.IsValid() || addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() || seen[addr.String()] {
			continue
		}
		seen[addr.String()] = true
		result = append(result, addr.String())
	}
	return result
}

func dnsUpstreams(servers []string) []string {
	upstreams := make([]string, 0, len(servers))
	for _, server := range servers {
		upstreams = append(upstreams, net.JoinHostPort(server, "53"))
	}
	return upstreams
}

func tunnelDNSServers(servers []string) ([]string, error) {
	if len(servers) == 0 {
		return nil, fmt.Errorf("tunnel DNS is empty; set [Interface] DNS or use --no-dns")
	}

	result := make([]string, 0, len(servers))
	for _, server := range servers {
		server = strings.TrimSpace(server)
		if server == "" {
			return nil, fmt.Errorf("tunnel DNS contains an empty server; set [Interface] DNS or use --no-dns")
		}
		if _, err := netip.ParseAddr(server); err != nil {
			return nil, fmt.Errorf("invalid tunnel DNS server %q: %w", server, err)
		}
		result = append(result, server)
	}

	return result, nil
}

func printDryRunPlan(commands []string) {
	if len(commands) == 0 {
		return
	}
	fmt.Println("[awg-proxy] Dry-run plan (no system changes applied):")
	for _, command := range commands {
		fmt.Printf("  - %s\n", command)
	}
}

type dryRunDeviceFactory struct {
	Recorder DryRunRecorder
}

func (f dryRunDeviceFactory) Create(name string, mtu int, _ bool) (Device, error) {
	if f.Recorder != nil {
		f.Recorder.RecordDryRun(fmt.Sprintf("create native TUN device %s mtu %d", name, mtu))
	}
	return dryRunDevice{name: name, recorder: f.Recorder}, nil
}

type dryRunDevice struct {
	name     string
	recorder DryRunRecorder
}

func (d dryRunDevice) Name() string {
	return d.name
}

func (d dryRunDevice) Up(string) error {
	if d.recorder != nil {
		d.recorder.RecordDryRun("bring up AmneziaWG device with resolved endpoint config")
	}
	return nil
}

func (d dryRunDevice) Close() error {
	if d.recorder != nil {
		d.recorder.RecordDryRun("close native TUN device")
	}
	return nil
}

type dryRunRouteManager struct {
	RouteManager routing.Manager
	Recorder     DryRunRecorder
	Fallback     routing.DefaultRoute
}

func (m dryRunRouteManager) ConfigureInterface(ctx context.Context, ifName string, addr netip.Prefix, mtu int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.Recorder != nil {
		m.Recorder.RecordDryRun(fmt.Sprintf("configure interface %s address %s mtu %d up", ifName, addr, mtu))
	}
	return nil
}

func (m dryRunRouteManager) DefaultRoute(ctx context.Context) (routing.DefaultRoute, error) {
	if m.RouteManager == nil {
		return m.defaultRouteFallback(nil), nil
	}

	route, err := m.RouteManager.DefaultRoute(ctx)
	if err == nil {
		return route, nil
	}

	return m.defaultRouteFallback(err), nil
}

func (m dryRunRouteManager) defaultRouteFallback(discoveryErr error) routing.DefaultRoute {
	fallback := m.Fallback
	if !fallback.Gateway.IsValid() || fallback.Device == "" {
		fallback = dryRunDefaultRouteFallback()
	}
	if m.Recorder != nil && discoveryErr != nil {
		m.Recorder.RecordDryRun(fmt.Sprintf("default route discovery failed: %v; using dry-run placeholder gateway %s dev %s", discoveryErr, fallback.Gateway, fallback.Device))
	}
	return fallback
}

func (m dryRunRouteManager) Apply(ctx context.Context, ifName string, plan routing.Plan, defaultRoute routing.DefaultRoute, cleanup routing.Cleanup) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	endpointIP := plan.EndpointBypass.Addr().String()
	if m.Recorder != nil {
		m.Recorder.RecordDryRun(fmt.Sprintf("add endpoint bypass route %s via %s dev %s", endpointIP, defaultRoute.Gateway, defaultRoute.Device))
	}
	cleanup.Add("delete endpoint bypass route", func() error {
		if m.Recorder != nil {
			m.Recorder.RecordDryRun("delete endpoint bypass route " + endpointIP)
		}
		return nil
	})

	for _, cidr := range plan.StaticBypassCIDRs {
		cidrText := cidr.String()
		if m.Recorder != nil {
			m.Recorder.RecordDryRun(fmt.Sprintf("add static bypass route %s via %s dev %s", cidrText, defaultRoute.Gateway, defaultRoute.Device))
		}
		cleanup.Add("delete static bypass route "+cidrText, func() error {
			if m.Recorder != nil {
				m.Recorder.RecordDryRun("delete static bypass route " + cidrText)
			}
			return nil
		})
	}

	for _, cidr := range plan.TunnelCIDRs {
		cidrText := cidr.String()
		if m.Recorder != nil {
			m.Recorder.RecordDryRun(fmt.Sprintf("add tunnel route %s via interface %s", cidrText, ifName))
		}
		cleanup.Add("delete tunnel route "+cidrText, func() error {
			if m.Recorder != nil {
				m.Recorder.RecordDryRun("delete tunnel route " + cidrText)
			}
			return nil
		})
	}

	return nil
}

func dryRunDefaultRouteFallback() routing.DefaultRoute {
	return routing.DefaultRoute{
		Gateway: netip.MustParseAddr("192.0.2.254"),
		Device:  "default0",
	}
}

func dryRunRecorderFromDeps(deps Deps) DryRunRecorder {
	switch factory := deps.DeviceFactory.(type) {
	case dryRunDeviceFactory:
		if factory.Recorder != nil {
			return factory.Recorder
		}
	case *dryRunDeviceFactory:
		if factory != nil && factory.Recorder != nil {
			return factory.Recorder
		}
	}
	switch manager := deps.RouteManager.(type) {
	case dryRunRouteManager:
		if manager.Recorder != nil {
			return manager.Recorder
		}
	case *dryRunRouteManager:
		if manager != nil && manager.Recorder != nil {
			return manager.Recorder
		}
	}
	switch manager := deps.DNSManager.(type) {
	case dryRunDNSManager:
		return manager.Recorder
	case *dryRunDNSManager:
		if manager != nil {
			return manager.Recorder
		}
	}
	return nil
}

type dryRunDomainBypassRuntime struct {
	Recorder DryRunRecorder
}

func (r dryRunDomainBypassRuntime) Start(ctx context.Context, config dnsruntime.DomainBypassConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.Recorder != nil {
		r.Recorder.RecordDryRun(fmt.Sprintf("start domain bypass DNS runtime %s tunnel upstreams %s bypass upstreams %s", config.ListenAddr, strings.Join(config.TunnelUpstreams, ", "), strings.Join(config.BypassUpstreams, ", ")))
	}
	return nil
}

func (r dryRunDomainBypassRuntime) Addr() string {
	return ""
}

func (r dryRunDomainBypassRuntime) Close() error {
	if r.Recorder != nil {
		r.Recorder.RecordDryRun("stop domain bypass DNS runtime")
	}
	return nil
}

type dryRunDynamicBypassRoutes struct {
	Recorder DryRunRecorder
}

func (r dryRunDynamicBypassRoutes) AddBypassRoute(ctx context.Context, prefix netip.Prefix, reason string, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.Recorder != nil {
		r.Recorder.RecordDryRun(fmt.Sprintf("add dynamic domain bypass route %s reason %s ttl %s", prefix, reason, ttl))
	}
	return nil
}

func (r dryRunDynamicBypassRoutes) Close() error {
	if r.Recorder != nil {
		r.Recorder.RecordDryRun("delete dynamic domain bypass routes")
	}
	return nil
}

type dryRunDNSManager struct {
	Recorder DryRunRecorder
}

func (m dryRunDNSManager) Apply(ctx context.Context, servers []string, cleanup dnsruntime.Cleanup) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.Recorder != nil {
		m.Recorder.RecordDryRun("set DNS servers " + strings.Join(servers, ", "))
	}
	cleanup.Add("restore DNS servers", func() error {
		if m.Recorder != nil {
			m.Recorder.RecordDryRun("restore previous DNS settings")
		}
		return nil
	})
	return nil
}

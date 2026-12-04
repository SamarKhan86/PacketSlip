package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/conn"
	"github.com/amnezia-vpn/amneziawg-go/device"
	"github.com/amnezia-vpn/amneziawg-go/tun"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

const (
	awgAdapterName = "PacketSlip"
	awgDefaultMTU  = 1280
)

type awgTunnelConfig struct {
	PrivateKey          string
	Address             string
	DNS                 []string
	MTU                 int
	Jc                  int
	Jmin                int
	Jmax                int
	S1                  int
	S2                  int
	H1                  int
	H2                  int
	H3                  int
	H4                  int
	PublicKey           string
	Endpoint            string
	AllowedIPs          []string
	PersistentKeepalive int
}

type activeAWGTunnel struct {
	dev        *device.Device
	tunDev     tun.Device
	luid       winipcfg.LUID
	physLUID   winipcfg.LUID
	epPrefix   netip.Prefix
	physNH     netip.Addr
	routeAdded bool
}

var (
	tunnelMu      sync.Mutex
	activeTunnel  *activeAWGTunnel
	wintunLoaded  bool
	wintunLoadErr error
)

func awgConfigPath() string {
	return filepath.Join(appDataDir(), "packetslip-warp.conf")
}

func parseAmneziaWGConfig(confText string) (awgTunnelConfig, error) {
	cfg := awgTunnelConfig{
		MTU:                 awgDefaultMTU,
		PersistentKeepalive: 25,
	}

	section := ""
	sc := bufio.NewScanner(strings.NewReader(confText))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)

		switch section {
		case "interface":
			switch key {
			case "privatekey":
				cfg.PrivateKey = val
			case "address":
				// Take the first IPv4 address if multiple comma-separated addresses exist.
				for _, part := range strings.Split(val, ",") {
					p := strings.TrimSpace(part)
					if p != "" && !strings.Contains(p, ":") {
						cfg.Address = p
						break
					}
				}
			case "dns":
				for _, part := range strings.Split(val, ",") {
					p := strings.TrimSpace(part)
					if p != "" && !strings.Contains(p, ":") {
						cfg.DNS = append(cfg.DNS, p)
					}
				}
			case "mtu":
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					cfg.MTU = n
				}
			case "jc":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.Jc = n
				}
			case "jmin":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.Jmin = n
				}
			case "jmax":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.Jmax = n
				}
			case "s1":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.S1 = n
				}
			case "s2":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.S2 = n
				}
			case "h1":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.H1 = n
				}
			case "h2":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.H2 = n
				}
			case "h3":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.H3 = n
				}
			case "h4":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.H4 = n
				}
			}
		case "peer":
			switch key {
			case "publickey":
				cfg.PublicKey = val
			case "endpoint":
				cfg.Endpoint = val
			case "allowedips":
				for _, part := range strings.Split(val, ",") {
					p := strings.TrimSpace(part)
					if p != "" {
						cfg.AllowedIPs = append(cfg.AllowedIPs, p)
					}
				}
			case "persistentkeepalive":
				if n, err := strconv.Atoi(val); err == nil && n >= 0 {
					cfg.PersistentKeepalive = n
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return awgTunnelConfig{}, err
	}

	if cfg.PrivateKey == "" {
		return awgTunnelConfig{}, errors.New("config missing PrivateKey")
	}
	if cfg.PublicKey == "" {
		return awgTunnelConfig{}, errors.New("config missing PublicKey")
	}
	if cfg.Endpoint == "" {
		return awgTunnelConfig{}, errors.New("config missing Endpoint")
	}
	if cfg.Address == "" {
		cfg.Address = "172.16.0.2/32"
	} else if !strings.Contains(cfg.Address, "/") {
		cfg.Address += "/32"
	}
	if _, err := netip.ParsePrefix(cfg.Address); err != nil {
		return awgTunnelConfig{}, fmt.Errorf("invalid tunnel address: %w", err)
	}
	if cfg.MTU < 576 || cfg.MTU > 1500 {
		return awgTunnelConfig{}, fmt.Errorf("invalid MTU %d (must be 576..1500)", cfg.MTU)
	}
	if cfg.Jc < 0 || cfg.Jmin < 0 || cfg.Jmax < cfg.Jmin || cfg.S1 < 0 || cfg.S2 < 0 || cfg.PersistentKeepalive < 0 {
		return awgTunnelConfig{}, errors.New("invalid negative tunnel obfuscation or keepalive parameter")
	}
	if len(cfg.AllowedIPs) == 0 {
		cfg.AllowedIPs = []string{"0.0.0.0/0"}
	}
	for i, aip := range cfg.AllowedIPs {
		p, err := netip.ParsePrefix(strings.TrimSpace(aip))
		if err != nil {
			return awgTunnelConfig{}, fmt.Errorf("invalid AllowedIPs entry %q: %w", aip, err)
		}
		cfg.AllowedIPs[i] = p.String()
	}
	if len(cfg.DNS) == 0 {
		cfg.DNS = []string{"1.1.1.1", "1.0.0.1"}
	}
	for _, dns := range cfg.DNS {
		if _, err := netip.ParseAddr(strings.TrimSpace(dns)); err != nil {
			return awgTunnelConfig{}, fmt.Errorf("invalid DNS address %q: %w", dns, err)
		}
	}
	if err := validateEndpointSyntax(cfg.Endpoint); err != nil {
		return awgTunnelConfig{}, err
	}
	return cfg, nil
}

func validateEndpointSyntax(endpoint string) error {
	ep := strings.TrimSpace(endpoint)
	if ep == "" || strings.ContainsAny(ep, "\r\n\x00 \t") {
		return errors.New("invalid endpoint format")
	}
	host, portStr, err := net.SplitHostPort(ep)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("invalid endpoint %q", ep)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid endpoint port %q", portStr)
	}
	return nil
}

func decodeWGKeyHex(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != 32 {
		return "", errors.New("invalid profile key")
	}
	return hex.EncodeToString(raw), nil
}

func resolveEndpointIP(endpoint string) (netip.Addr, string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(endpoint))
	if err != nil {
		return netip.Addr{}, "", fmt.Errorf("invalid endpoint %q: %w", endpoint, err)
	}
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is4() {
		return addr, net.JoinHostPort(addr.String(), port), nil
	}
	ipAddr, err := net.ResolveIPAddr("ip4", host)
	if err != nil {
		return netip.Addr{}, "", fmt.Errorf("resolve endpoint %q: %w", host, err)
	}
	addr, ok := netip.AddrFromSlice(ipAddr.IP.To4())
	if !ok {
		return netip.Addr{}, "", fmt.Errorf("non-IPv4 endpoint address for %q", host)
	}
	return addr, net.JoinHostPort(addr.String(), port), nil
}

func buildAmneziaWGUAPI(cfg awgTunnelConfig) (string, error) {
	privHex, err := decodeWGKeyHex(cfg.PrivateKey)
	if err != nil {
		return "", fmt.Errorf("private key: %w", err)
	}
	pubHex, err := decodeWGKeyHex(cfg.PublicKey)
	if err != nil {
		return "", fmt.Errorf("public key: %w", err)
	}
	if err := validateEndpointSyntax(cfg.Endpoint); err != nil {
		return "", err
	}
	if cfg.Jc < 0 || cfg.Jmin < 0 || cfg.Jmax < cfg.Jmin || cfg.S1 < 0 || cfg.S2 < 0 || cfg.PersistentKeepalive < 0 {
		return "", errors.New("invalid tunnel parameters")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", privHex)
	fmt.Fprintf(&b, "jc=%d\n", cfg.Jc)
	fmt.Fprintf(&b, "jmin=%d\n", cfg.Jmin)
	fmt.Fprintf(&b, "jmax=%d\n", cfg.Jmax)
	fmt.Fprintf(&b, "s1=%d\n", cfg.S1)
	fmt.Fprintf(&b, "s2=%d\n", cfg.S2)
	fmt.Fprintf(&b, "h1=%d\n", cfg.H1)
	fmt.Fprintf(&b, "h2=%d\n", cfg.H2)
	fmt.Fprintf(&b, "h3=%d\n", cfg.H3)
	fmt.Fprintf(&b, "h4=%d\n", cfg.H4)
	fmt.Fprintf(&b, "public_key=%s\n", pubHex)
	fmt.Fprintf(&b, "endpoint=%s\n", strings.TrimSpace(cfg.Endpoint))
	for _, aip := range cfg.AllowedIPs {
		p, err := netip.ParsePrefix(strings.TrimSpace(aip))
		if err != nil {
			return "", fmt.Errorf("invalid allowed_ip %q: %w", aip, err)
		}
		fmt.Fprintf(&b, "allowed_ip=%s\n", p.String())
	}
	if cfg.PersistentKeepalive > 0 {
		fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", cfg.PersistentKeepalive)
	}
	return b.String(), nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func ensureVerifiedFile(path string, expected []byte, perm os.FileMode) error {
	wantSum := sha256.Sum256(expected)
	if existing, err := os.ReadFile(path); err == nil && sha256.Sum256(existing) == wantSum {
		return nil
	}
	if err := writeFileAtomic(path, expected, perm); err != nil {
		return err
	}
	written, err := os.ReadFile(path)
	if err != nil || sha256.Sum256(written) != wantSum {
		return errors.New("integrity check failed for network driver")
	}
	return nil
}

func ensureWintunDLL() (string, error) {
	if len(embeddedWintunDLL) == 0 {
		return "", errors.New("embedded network driver missing")
	}
	dir := filepath.Join(appDataDir(), "wintun")
	dllPath := filepath.Join(dir, "wintun.dll")
	if err := ensureVerifiedFile(dllPath, embeddedWintunDLL, 0o644); err != nil {
		return "", err
	}

	_ = windows.SetDllDirectory(dir)
	if !wintunLoaded {
		if _, err := windows.LoadLibrary(dllPath); err != nil {
			wintunLoadErr = err
			return "", fmt.Errorf("load wintun driver: %w", err)
		}
		wintunLoaded = true
	}
	return dllPath, nil
}

func findPhysicalDefaultRoute(excludeLUID winipcfg.LUID) (winipcfg.LUID, netip.Addr, error) {
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return 0, netip.Addr{}, err
	}
	defaultPrefix := netip.MustParsePrefix("0.0.0.0/0")
	bestScore := ^uint64(0)
	var bestLUID winipcfg.LUID
	var bestNH netip.Addr
	found := false

	for i := range rows {
		r := &rows[i]
		if r.Loopback || (excludeLUID != 0 && r.InterfaceLUID == excludeLUID) {
			continue
		}
		if r.DestinationPrefix.Prefix() != defaultPrefix {
			continue
		}
		nh := r.NextHop.Addr()
		if !nh.IsValid() || nh.IsUnspecified() {
			continue
		}
		score := uint64(r.Metric)
		if ipif, err := r.InterfaceLUID.IPInterface(windows.AF_INET); err == nil {
			score += uint64(ipif.Metric)
		}
		if !found || score < bestScore {
			found = true
			bestScore = score
			bestLUID = r.InterfaceLUID
			bestNH = nh
		}
	}
	if !found {
		return 0, netip.Addr{}, errors.New("no active physical internet gateway found")
	}
	return bestLUID, bestNH, nil
}

func parseLastHandshakeSec(ipcOut string) int64 {
	sc := bufio.NewScanner(strings.NewReader(ipcOut))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if val, ok := strings.CutPrefix(line, "last_handshake_time_sec="); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
			return n
		}
	}
	return 0
}

func tearDownTunnelLocked(t *activeAWGTunnel) {
	if t == nil {
		return
	}
	if t.dev != nil {
		t.dev.Close()
	} else if t.tunDev != nil {
		_ = t.tunDev.Close()
	}
	if t.routeAdded && t.physLUID != 0 && t.epPrefix.IsValid() {
		_ = t.physLUID.DeleteRoute(t.epPrefix, t.physNH)
	}
}

func startOnlineTunnelFromFile(ctx context.Context, confPath string) error {
	raw, err := os.ReadFile(confPath)
	if err != nil {
		return fmt.Errorf("read online config: %w", err)
	}
	cfg, err := parseAmneziaWGConfig(string(raw))
	if err != nil {
		return err
	}
	epIP, resolvedEP, err := resolveEndpointIP(cfg.Endpoint)
	if err != nil {
		return err
	}
	cfg.Endpoint = resolvedEP

	uapi, err := buildAmneziaWGUAPI(cfg)
	if err != nil {
		return err
	}

	tunnelMu.Lock()
	if activeTunnel != nil {
		tearDownTunnelLocked(activeTunnel)
		activeTunnel = nil
	}
	tunnelMu.Unlock()

	if _, err := ensureWintunDLL(); err != nil {
		return err
	}

	physLUID, physNH, err := findPhysicalDefaultRoute(0)
	if err != nil {
		return err
	}

	epPrefix := netip.PrefixFrom(epIP, 32)
	routeAdded := false
	if err := physLUID.AddRoute(epPrefix, physNH, 0); err != nil {
		if !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			return fmt.Errorf("add endpoint route: %w", err)
		}
	} else {
		routeAdded = true
	}

	t := &activeAWGTunnel{
		physLUID:   physLUID,
		epPrefix:   epPrefix,
		physNH:     physNH,
		routeAdded: routeAdded,
	}
	cleanupOnErr := func() {
		tearDownTunnelLocked(t)
	}

	tunDev, err := tun.CreateTUN(awgAdapterName, cfg.MTU)
	if err != nil {
		cleanupOnErr()
		return fmt.Errorf("create virtual adapter: %w", err)
	}
	t.tunDev = tunDev

	nativeTun, ok := tunDev.(*tun.NativeTun)
	if !ok {
		cleanupOnErr()
		return errors.New("unexpected virtual adapter implementation")
	}
	luid := winipcfg.LUID(nativeTun.LUID())
	t.luid = luid

	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.dev = dev

	if err := dev.IpcSet(uapi); err != nil {
		cleanupOnErr()
		return fmt.Errorf("configure online tunnel: %w", err)
	}
	if err := dev.Up(); err != nil {
		cleanupOnErr()
		return fmt.Errorf("start online tunnel: %w", err)
	}

	addrPrefix, err := netip.ParsePrefix(cfg.Address)
	if err != nil {
		cleanupOnErr()
		return fmt.Errorf("invalid tunnel address %q: %w", cfg.Address, err)
	}
	if err := luid.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{addrPrefix}); err != nil {
		cleanupOnErr()
		return fmt.Errorf("assign tunnel IP: %w", err)
	}

	var dnsAddrs []netip.Addr
	for _, s := range cfg.DNS {
		if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			dnsAddrs = append(dnsAddrs, a)
		}
	}
	if len(dnsAddrs) == 0 {
		dnsAddrs = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")}
	}
	if err := luid.SetDNS(windows.AF_INET, dnsAddrs, nil); err != nil {
		cleanupOnErr()
		return fmt.Errorf("set tunnel DNS: %w", err)
	}

	if ipif, err := luid.IPInterface(windows.AF_INET); err == nil {
		ipif.NLMTU = uint32(cfg.MTU)
		ipif.UseAutomaticMetric = false
		ipif.Metric = 5
		if err := ipif.Set(); err != nil {
			cleanupOnErr()
			return fmt.Errorf("configure tunnel interface: %w", err)
		}
	}

	splitRoutes := []*winipcfg.RouteData{
		{Destination: netip.MustParsePrefix("0.0.0.0/1"), NextHop: netip.IPv4Unspecified(), Metric: 0},
		{Destination: netip.MustParsePrefix("128.0.0.0/1"), NextHop: netip.IPv4Unspecified(), Metric: 0},
	}
	if err := luid.SetRoutesForFamily(windows.AF_INET, splitRoutes); err != nil {
		cleanupOnErr()
		return fmt.Errorf("apply tunnel routes: %w", err)
	}

	// Wait up to 5 seconds for the AmneziaWG handshake to complete.
	deadline := time.Now().Add(5 * time.Second)
	handshaked := false
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			cleanupOnErr()
			return ctx.Err()
		}
		if ipc, err := dev.IpcGet(); err == nil && parseLastHandshakeSec(ipc) > 0 {
			handshaked = true
			break
		}
		select {
		case <-ctx.Done():
			cleanupOnErr()
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	if !handshaked {
		cleanupOnErr()
		return errors.New("online route timed out during handshake")
	}

	tunnelMu.Lock()
	activeTunnel = t
	tunnelMu.Unlock()
	return nil
}

func stopOnlineTunnel() {
	tunnelMu.Lock()
	t := activeTunnel
	activeTunnel = nil
	tunnelMu.Unlock()
	tearDownTunnelLocked(t)
}

func onlineTunnelActive() bool {
	tunnelMu.Lock()
	defer tunnelMu.Unlock()
	return activeTunnel != nil
}

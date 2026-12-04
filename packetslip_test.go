package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		code int
		want string
	}{
		{200, "HTTP 200 OK"},
		{204, "HTTP 204 OK"},
		{301, "HTTP 301 REDIRECT (not followed)"},
		{403, "HTTP 403 REACHED / ACCESS LIMITED"},
		{451, "HTTP 451 REACHED / ACCESS LIMITED"},
		{502, "HTTP 502 REACHED / ERROR"},
	}
	for _, tc := range cases {
		if got := classify(tc.code); got != tc.want {
			t.Fatalf("classify(%d) = %q, want %q", tc.code, got, tc.want)
		}
	}
}

func TestAccessSummary(t *testing.T) {
	results := []probeResult{
		{Name: "Steam Store", Host: "store.steampowered.com", OK: true, Responded: true, Message: "HTTP 200 OK"},
		{Name: "Reddit", Host: "www.reddit.com", OK: false, Responded: true, Message: "HTTP 403 REACHED / ACCESS LIMITED"},
		{Name: "Discord web", Host: "discord.com", OK: false, Responded: false, Message: "HTTPS failed: timeout"},
	}
	okCount, respCount, text := accessSummary(results)
	if okCount != 1 || respCount != 2 {
		t.Fatalf("got ok=%d resp=%d, want 1, 2", okCount, respCount)
	}
	if !strings.Contains(text, "1/3 HTTPS endpoints returned 2xx; 2 responded.") {
		t.Fatalf("unexpected summary text:\n%s", text)
	}
}

func TestStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(jobObjectExtendedLimitInformation{}); got != 144 {
		t.Fatalf("jobObjectExtendedLimitInformation size = %d, want 144", got)
	}
	if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
		t.Fatalf("notifyIconDataW size = %d, want 976", got)
	}
	if got := unsafe.Sizeof(drawItemStruct{}); got != 64 {
		t.Fatalf("drawItemStruct size = %d, want 64", got)
	}
	if got := unsafe.Sizeof(paintStruct{}); got != 72 {
		t.Fatalf("paintStruct size = %d, want 72", got)
	}
}

func TestJobObjectKillsChildImmediately(t *testing.T) {
	jobObj, err := createKillOnCloseJob()
	if err != nil {
		t.Fatalf("createKillOnCloseJob failed: %v", err)
	}

	cmd := exec.Command("ping.exe", "-n", "30", "127.0.0.1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		jobObj.terminateAndClose()
		t.Fatalf("failed to start child: %v", err)
	}

	if err := jobObj.assignPID(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		jobObj.terminateAndClose()
		t.Fatalf("assignPID failed: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	start := time.Now()
	jobObj.terminateAndClose()

	select {
	case <-done:
		if time.Since(start) > 2*time.Second {
			t.Fatalf("child exited too slowly: %v", time.Since(start))
		}
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("child process did not exit within 2s after TerminateJobObject")
	}
}

func TestWarpStatusIncompatible(t *testing.T) {
	cases := []struct {
		status string
		want   string
	}{
		{"Status update: Disconnected\nReason: Manual Disconnection", ""},
		{"Status update: Connected", "Cloudflare WARP"},
		{"Status update: Connecting", "Cloudflare WARP"},
		{"Connected to Cloudflare WARP", "Cloudflare WARP"},
		{"WARP status unavailable", "WARP (active or status unknown)"},
	}
	for _, tc := range cases {
		got, _ := warpStatusIncompatible(tc.status)
		if got != tc.want {
			t.Fatalf("warpStatusIncompatible(%q) = %q, want %q", tc.status, got, tc.want)
		}
	}
}

func TestExtractEmbeddedEngines(t *testing.T) {
	engines := map[string][]string{
		"goodbyedpi": {"goodbyedpi.exe", "WinDivert.dll", "WinDivert64.sys"},
		"zapret":     {"winws.exe", "cygwin1.dll", "WinDivert.dll", "WinDivert64.sys"},
	}
	for eng, files := range engines {
		dir := filepath.Join(t.TempDir(), eng)
		exePath, err := extractEmbeddedEngine(eng, dir)
		if err != nil {
			t.Fatalf("extractEmbeddedEngine(%s) failed: %v", eng, err)
		}
		if _, err := os.Stat(exePath); err != nil {
			t.Fatalf("main exe missing for %s: %v", eng, err)
		}
		for _, f := range files {
			info, err := os.Stat(filepath.Join(dir, f))
			if err != nil || info.Size() == 0 {
				t.Fatalf("expected non-empty embedded file %s/%s (err=%v)", eng, f, err)
			}
		}
	}
}

func TestScoreResults(t *testing.T) {
	steamReddit := []probeResult{
		{Host: "store.steampowered.com", OK: true},
		{Host: "www.reddit.com", OK: true},
	}
	discordRiot := []probeResult{
		{Host: "discord.com", OK: true},
		{Host: "auth.riotgames.com", OK: true},
	}
	if scoreResults(discordRiot) <= scoreResults(steamReddit) {
		t.Fatalf("expected Discord+Riot score (%d) > Steam+Reddit score (%d)", scoreResults(discordRiot), scoreResults(steamReddit))
	}
}

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := appConfig{
		FullStrategyID:   "gdpi-5-ttl",
		LastWarpEndpoint: "188.114.97.135:8886",
	}
	if err := saveConfigTo(path, want); err != nil {
		t.Fatalf("saveConfigTo failed: %v", err)
	}
	got := loadConfigFrom(path)
	if got != want {
		t.Fatalf("loadConfigFrom = %+v, want %+v", got, want)
	}
}

func TestBuildWireGuardHandshakeInit(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privB64 := base64.StdEncoding.EncodeToString(priv.Bytes())
	pkt, err := buildWireGuardHandshakeInit(privB64, warpServerPubKey)
	if err != nil {
		t.Fatalf("buildWireGuardHandshakeInit failed: %v", err)
	}
	if len(pkt) != 148 {
		t.Fatalf("packet length = %d, want 148", len(pkt))
	}
	if pkt[0] != 1 {
		t.Fatalf("message type = %d, want 1", pkt[0])
	}
	allZeroMAC1 := true
	for _, b := range pkt[116:132] {
		if b != 0 {
			allZeroMAC1 = false
			break
		}
	}
	if allZeroMAC1 {
		t.Fatal("MAC1 should not be all zeros")
	}
}

func TestFormatAmneziaWGConfig(t *testing.T) {
	conf := formatAmneziaWGConfig("TESTPRIVKEY=", "172.16.0.2/32", "188.114.97.135:8886")
	for _, want := range []string{
		"PrivateKey = TESTPRIVKEY=",
		"Address = 172.16.0.2/32",
		"Jc = 5",
		"Jmin = 50",
		"Jmax = 100",
		"H1 = 1",
		"H4 = 4",
		"PublicKey = " + warpServerPubKey,
		"Endpoint = 188.114.97.135:8886",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("config missing %q:\n%s", want, conf)
		}
	}
}

func TestComputeServicesLocalVsOnline(t *testing.T) {
	results := []probeResult{
		{Host: "store.steampowered.com", OK: true},
		{Host: "www.reddit.com", OK: true},
		{Host: "discord.com", OK: true},
		{Host: "auth.riotgames.com", OK: true},
		{Host: "status.riotgames.com", OK: true},
	}

	localSvc := computeServices(results, false)
	if !localSvc[0] || !localSvc[1] || !localSvc[2] {
		t.Fatalf("expected Steam, Reddit, Discord active in local mode, got %v", localSvc)
	}
	if localSvc[3] {
		t.Fatalf("expected Games to stay Standby (false) in local mode, got %v", localSvc)
	}

	onlineSvc := computeServices(results, true)
	if !onlineSvc[0] || !onlineSvc[1] || !onlineSvc[2] || !onlineSvc[3] {
		t.Fatalf("expected all 4 services active in online mode, got %v", onlineSvc)
	}
}

func TestEmbeddedLogoIcon(t *testing.T) {
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	if !bytes.HasPrefix(embeddedLogoPNG, pngSig) {
		t.Fatalf("embeddedLogoPNG missing valid PNG signature (len=%d)", len(embeddedLogoPNG))
	}
	h := createAppIcon(32)
	if h == 0 {
		t.Fatal("createAppIcon(32) returned 0")
	}
	_, _, _ = procDestroyIcon.Call(h)
}

func TestParseAndBuildAmneziaWGUAPI(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privB64 := base64.StdEncoding.EncodeToString(priv.Bytes())
	privHexWant := hex.EncodeToString(priv.Bytes())
	pubRaw, err := base64.StdEncoding.DecodeString(warpServerPubKey)
	if err != nil {
		t.Fatal(err)
	}
	pubHexWant := hex.EncodeToString(pubRaw)

	confText := formatAmneziaWGConfig(privB64, "172.16.0.2/32", "188.114.97.135:8886")
	parsed, err := parseAmneziaWGConfig(confText)
	if err != nil {
		t.Fatalf("parseAmneziaWGConfig failed: %v", err)
	}
	uapi, err := buildAmneziaWGUAPI(parsed)
	if err != nil {
		t.Fatalf("buildAmneziaWGUAPI failed: %v", err)
	}

	for _, want := range []string{
		"private_key=" + privHexWant,
		"jc=5",
		"jmin=50",
		"jmax=100",
		"s1=0",
		"s2=0",
		"h1=1",
		"h2=2",
		"h3=3",
		"h4=4",
		"public_key=" + pubHexWant,
		"endpoint=188.114.97.135:8886",
		"allowed_ip=0.0.0.0/0",
		"persistent_keepalive_interval=25",
	} {
		if !strings.Contains(uapi, want) {
			t.Fatalf("UAPI output missing %q:\n%s", want, uapi)
		}
	}
}

func TestEmbeddedWintunDLL(t *testing.T) {
	if len(embeddedWintunDLL) <= 100000 {
		t.Fatalf("embeddedWintunDLL unexpectedly small: %d bytes", len(embeddedWintunDLL))
	}
	if embeddedWintunDLL[0] != 'M' || embeddedWintunDLL[1] != 'Z' {
		t.Fatalf("embeddedWintunDLL missing PE MZ header: %v", embeddedWintunDLL[:2])
	}
}

func TestParseAndBuildAmneziaWGRejectsInjection(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privB64 := base64.StdEncoding.EncodeToString(priv.Bytes())

	badUAPI := awgTunnelConfig{
		PrivateKey: privB64,
		PublicKey:  warpServerPubKey,
		Endpoint:   "188.114.97.135:8886\nreplace_peers=true",
		AllowedIPs: []string{"0.0.0.0/0"},
	}
	if _, err := buildAmneziaWGUAPI(badUAPI); err == nil {
		t.Fatal("expected buildAmneziaWGUAPI to reject newline in Endpoint")
	}

	badCIDR := awgTunnelConfig{
		PrivateKey: privB64,
		PublicKey:  warpServerPubKey,
		Endpoint:   "188.114.97.135:8886",
		AllowedIPs: []string{"0.0.0.0/0\nreplace_peers=true"},
	}
	if _, err := buildAmneziaWGUAPI(badCIDR); err == nil {
		t.Fatal("expected buildAmneziaWGUAPI to reject invalid/injected AllowedIPs")
	}

	badConf := formatAmneziaWGConfig(privB64, "172.16.0.2/32", "188.114.97.135:99999")
	if _, err := parseAmneziaWGConfig(badConf); err == nil {
		t.Fatal("expected parseAmneziaWGConfig to reject out-of-range port")
	}
}

func TestEnsureVerifiedFileDetectsTampering(t *testing.T) {
	p := filepath.Join(t.TempDir(), "driver.bin")
	want := []byte("verified-binary-payload")
	if err := os.WriteFile(p, []byte("tampered-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureVerifiedFile(p, want, 0o600); err != nil {
		t.Fatalf("ensureVerifiedFile failed: %v", err)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("expected tampered file to be replaced cleanly")
	}
}

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type probeTarget struct {
	Name string
	Host string
	Path string
}

var probeTargets = []probeTarget{
	{Name: "Steam Store", Host: "store.steampowered.com", Path: "/"},
	{Name: "Steam Community", Host: "steamcommunity.com", Path: "/"},
	{Name: "Discord web", Host: "discord.com", Path: "/app"},
	{Name: "Discord gateway API", Host: "discord.com", Path: "/api/v10/gateway"},
	{Name: "Riot authentication", Host: "auth.riotgames.com", Path: "/.well-known/openid-configuration"},
	{Name: "Riot status", Host: "status.riotgames.com", Path: "/"},
	{Name: "Reddit", Host: "www.reddit.com", Path: "/"},
	{Name: "Google (control)", Host: "www.google.com", Path: "/"},
}

func probeAccess(ctx context.Context, target probeTarget) probeResult {
	res := probeResult{
		Name: target.Name,
		Host: target.Host,
		Path: target.Path,
	}

	pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	if _, err := net.DefaultResolver.LookupHost(pctx, target.Host); err != nil {
		res.Message = "DNS failed: " + err.Error()
		return res
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(pctx, http.MethodGet, "https://"+target.Host+target.Path, nil)
	if err != nil {
		res.Message = "HTTPS failed: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "PacketSlip/0.6")

	resp, err := client.Do(req)
	if err != nil {
		res.Message = "HTTPS failed: " + err.Error()
		return res
	}
	resp.Body.Close()

	res.StatusCode = resp.StatusCode
	res.Responded = true
	res.OK = resp.StatusCode >= 200 && resp.StatusCode < 300
	res.Message = classify(resp.StatusCode)
	return res
}

func checkAccess(ctx context.Context) []probeResult {
	results := make([]probeResult, len(probeTargets))
	var wg sync.WaitGroup
	for i, t := range probeTargets {
		wg.Add(1)
		go func(idx int, target probeTarget) {
			defer wg.Done()
			results[idx] = probeAccess(ctx, target)
		}(i, t)
	}
	wg.Wait()
	return results
}

func controlOK(results []probeResult) bool {
	for _, r := range results {
		if r.Host == "www.google.com" {
			return r.OK
		}
	}
	return false
}

func autoAccess(ctx context.Context, alternate bool) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}

	logLine("BEFORE ENGINE")
	before := checkAccess(ctx)
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	beforeOK, _, beforeText := accessSummary(before)
	logLine(beforeText)

	if beforeOK == len(before) {
		msg := "DIRECT - all tested HTTPS endpoints returned 2xx\r\nNo website engine needed for tested endpoints. Native app connectivity remains unverified."
		return "direct", msg, nil
	}

	procs, err := names(ctx)
	if err == nil {
		if bad, why := incompatible(ctx, procs); bad != "" {
			return "", "", fmt.Errorf("%s is active; use direct mode (%s)", bad, why)
		}
		if procs["goodbyedpi.exe"] && !running() {
			return "", "", fmt.Errorf("Another GoodbyeDPI process is running. Close it separately.")
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}

	logLine("Checking optional speed baseline...")
	directSpeed := speedCheck(ctx)
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	logLine("Direct speed: " + directSpeed.String())
	if !directSpeed.OK {
		logLine("Speed sample unavailable; continuing connection checks.")
	}

	logLine("Preparing verified official engine...")
	dataDir := appDataDir()
	zipBytes, err := fetchArchive(ctx, dataDir)
	if err != nil {
		return "", "", err
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}

	presets := []struct {
		label string
		flag  string
	}{
		{label: "Preset: Recommended (-9)", flag: "-9"},
		{label: "Preset: Alternate (-5)", flag: "-5"},
	}
	if alternate {
		presets[0], presets[1] = presets[1], presets[0]
	}

	beforeControlOK := controlOK(before)

	for _, preset := range presets {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}

		runDir, err := os.MkdirTemp(dataDir, "engine-run-*")
		if err != nil {
			return "", "", err
		}
		exePath, err := unpackEngine(zipBytes, runDir)
		if err != nil {
			_ = os.RemoveAll(runDir)
			return "", "", err
		}

		logLine("Testing website engine (" + preset.label + ")...")
		if err := begin(ctx, exePath, []string{preset.flag}, runDir); err != nil {
			_ = os.RemoveAll(runDir)
			return "", "", err
		}

		select {
		case <-ctx.Done():
			stopForce()
			return "", "", ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}

		if !running() {
			logLine("engine exited during checks; see engine.log")
			stopOnlyEngine()
			continue
		}

		if procs, perr := names(ctx); perr == nil {
			if bad, _ := incompatible(ctx, procs); bad != "" {
				stopForce()
				return "", "", fmt.Errorf("Direct - compatibility guard stopped engine (%s)", bad)
			}
		}

		logLine("RECHECK")
		after := checkAccess(ctx)
		if err := ctx.Err(); err != nil {
			stopForce()
			return "", "", err
		}
		afterOK, _, afterText := accessSummary(after)
		logLine(afterText)

		improved := afterOK > beforeOK
		controlBroken := beforeControlOK && !controlOK(after)
		if !improved || controlBroken {
			stopOnlyEngine()
			logLine("NO VERIFIED IMPROVEMENT - engine stopped")
			continue
		}

		if directSpeed.OK {
			logLine("Comparing connection performance...")
			s1 := speedCheck(ctx)
			logLine("Engine speed: " + s1.String())
			if err := ctx.Err(); err != nil {
				stopForce()
				return "", "", err
			}
			if !s1.OK || s1.Mbps < directSpeed.Mbps*0.5 {
				s2 := speedCheck(ctx)
				logLine("Repeat engine speed: " + s2.String())
				if err := ctx.Err(); err != nil {
					stopForce()
					return "", "", err
				}
				if !s2.OK || s2.Mbps < directSpeed.Mbps*0.5 {
					stopForce()
					return "", "", fmt.Errorf("Direct - performance guard stopped engine (Measured slowdown or sample failure; engine stopped.)")
				}
			}
		} else {
			logLine("Speed sample unavailable. Speed comparison skipped; HTTPS and compatibility guards remain active.")
		}

		status := fmt.Sprintf("RUNNING - %d/%d HTTPS OK (native apps unverified)", afterOK, len(after))
		if !directSpeed.OK {
			status += " (speed unverified)"
		}
		return preset.label, status, nil
	}

	stopForce()
	return "", "", fmt.Errorf("No verified improvement or a previously working control failed. Engine stopped. Native app ports may need network administrator approval.")
}

func appDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "PacketSlip")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

package main

import (
	"context"
	"crypto/tls"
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
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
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
	req.Header.Set("User-Agent", "PacketSlip/1.0")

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

func tryStrategy(ctx context.Context, st strategy, dataDir string, beforeOK int, beforeControlOK bool, directSpeed speedSample) (bool, []probeResult, int, error) {
	runDir, err := os.MkdirTemp(dataDir, "engine-run-*")
	if err != nil {
		return false, nil, 0, err
	}
	exePath, err := extractEmbeddedEngine(st.Engine, runDir)
	if err != nil {
		_ = os.RemoveAll(runDir)
		return false, nil, 0, err
	}

	setStatus("Optimizing local route...")
	logLine("Testing " + st.Name + "...")
	if err := begin(ctx, exePath, st.Args, runDir); err != nil {
		_ = os.RemoveAll(runDir)
		return false, nil, 0, err
	}

	select {
	case <-ctx.Done():
		stopForce()
		return false, nil, 0, ctx.Err()
	case <-time.After(1200 * time.Millisecond):
	}

	if !running() {
		logLine("Engine exited during check (" + st.ID + "); see engine.log")
		stopOnlyEngine()
		return false, nil, 0, nil
	}

	if procs, perr := names(ctx); perr == nil {
		if bad, _ := incompatible(ctx, procs); bad != "" {
			stopForce()
			return false, nil, 0, fmt.Errorf("Compatibility guard paused setup (%s)", bad)
		}
	}

	after := checkAccess(ctx)
	if err := ctx.Err(); err != nil {
		stopForce()
		return false, nil, 0, err
	}

	afterOK, _, afterText := accessSummary(after)
	logLine(st.Name + ":\r\n" + afterText)

	improved := afterOK > beforeOK
	controlBroken := beforeControlOK && !controlOK(after)
	if !improved || controlBroken {
		stopOnlyEngine()
		return false, after, 0, nil
	}

	if directSpeed.OK {
		logLine("Comparing connection performance...")
		s1 := speedCheck(ctx)
		logLine("Engine speed: " + s1.String())
		if err := ctx.Err(); err != nil {
			stopForce()
			return false, nil, 0, err
		}
		if !s1.OK || s1.Mbps < directSpeed.Mbps*0.5 {
			s2 := speedCheck(ctx)
			logLine("Repeat engine speed: " + s2.String())
			if err := ctx.Err(); err != nil {
				stopForce()
				return false, nil, 0, err
			}
			if !s2.OK || s2.Mbps < directSpeed.Mbps*0.5 {
				stopOnlyEngine()
				logLine("Performance guard rejected " + st.ID)
				return false, after, 0, nil
			}
		}
	}

	return true, after, scoreResults(after), nil
}

func launchFinalStrategy(ctx context.Context, st strategy, dataDir string) error {
	runDir, err := os.MkdirTemp(dataDir, "engine-run-*")
	if err != nil {
		return err
	}
	exePath, err := extractEmbeddedEngine(st.Engine, runDir)
	if err != nil {
		_ = os.RemoveAll(runDir)
		return err
	}
	if err := begin(ctx, exePath, st.Args, runDir); err != nil {
		_ = os.RemoveAll(runDir)
		return err
	}
	select {
	case <-ctx.Done():
		stopForce()
		return ctx.Err()
	case <-time.After(800 * time.Millisecond):
	}
	if !running() {
		stopOnlyEngine()
		return fmt.Errorf("local routing process exited unexpectedly")
	}
	return nil
}

func autoConnect(ctx context.Context, forceRescan bool) (string, string, error) {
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
		msg := "DIRECT - all tested HTTPS endpoints returned 2xx\r\nNo bypass engine needed for tested endpoints."
		return "direct", msg, nil
	}

	if procs, err := names(ctx); err == nil {
		if bad, _ := incompatible(ctx, procs); bad != "" {
			return "", "", fmt.Errorf("%s is active; close it or use Setup online", bad)
		}
		if (procs["goodbyedpi.exe"] || procs["winws.exe"]) && !running() {
			return "", "", fmt.Errorf("Another network routing process is already running.")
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

	dataDir := appDataDir()
	beforeControlOK := controlOK(before)
	cfg := loadConfig()

	if !forceRescan {
		if saved, ok := findStrategyByID(cfg.FullStrategyID); ok {
			logLine("Trying saved strategy: " + saved.Name)
			okRun, after, _, err := tryStrategy(ctx, saved, dataDir, beforeOK, beforeControlOK, directSpeed)
			if err != nil {
				return "", "", err
			}
			if okRun {
				afterOK := 0
				for _, r := range after {
					if r.OK {
						afterOK++
					}
				}
				status := fmt.Sprintf("RUNNING (%s) - %d/%d HTTPS OK", saved.Name, afterOK, len(after))
				return saved.Name, status, nil
			}
			logLine("Saved strategy did not improve access; scanning all strategies...")
		}
	}

	var bestStrategy *strategy
	var bestResults []probeResult
	bestScore := -1
	bestRunning := false

	for _, cand := range fullStrategies {
		if err := ctx.Err(); err != nil {
			stopForce()
			return "", "", err
		}
		okRun, after, sc, err := tryStrategy(ctx, cand, dataDir, beforeOK, beforeControlOK, directSpeed)
		if err != nil {
			return "", "", err
		}
		if !okRun {
			continue
		}
		afterOK := 0
		for _, r := range after {
			if r.OK {
				afterOK++
			}
		}
		if sc > bestScore {
			copySt := cand
			bestStrategy = &copySt
			bestResults = after
			bestScore = sc
		}
		if afterOK == len(after) {
			bestRunning = true
			break
		}
		stopOnlyEngine()
	}

	if bestStrategy == nil {
		stopForce()
		return "", "", fmt.Errorf("Could not find a working local route on this network.")
	}

	if !bestRunning {
		setStatus("Activating local route...")
		logLine("Activating best strategy: " + bestStrategy.Name)
		if err := launchFinalStrategy(ctx, *bestStrategy, dataDir); err != nil {
			stopForce()
			return "", "", err
		}
	}

	cfg.FullStrategyID = bestStrategy.ID
	_ = saveConfig(cfg)

	afterOK := 0
	for _, r := range bestResults {
		if r.OK {
			afterOK++
		}
	}
	status := fmt.Sprintf("RUNNING (%s) - %d/%d HTTPS OK", bestStrategy.Name, afterOK, len(bestResults))
	return bestStrategy.Name, status, nil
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

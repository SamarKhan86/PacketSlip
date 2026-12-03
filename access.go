package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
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
	return probeAccessWithProxy(ctx, target, "")
}

func probeAccessWithProxy(ctx context.Context, target probeTarget, proxyURL string) probeResult {
	res := probeResult{
		Name: target.Name,
		Host: target.Host,
		Path: target.Path,
	}

	pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	if proxyURL == "" {
		if _, err := net.DefaultResolver.LookupHost(pctx, target.Host); err != nil {
			res.Message = "DNS failed: " + err.Error()
			return res
		}
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
	}
	if proxyURL != "" {
		if pu, err := url.Parse(proxyURL); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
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
	return checkAccessWithProxy(ctx, "")
}

func checkAccessWithProxy(ctx context.Context, proxyURL string) []probeResult {
	results := make([]probeResult, len(probeTargets))
	var wg sync.WaitGroup
	for i, t := range probeTargets {
		wg.Add(1)
		go func(idx int, target probeTarget) {
			defer wg.Done()
			results[idx] = probeAccessWithProxy(ctx, target, proxyURL)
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

	setStatus("Testing " + st.Name + "...")
	logLine("Testing " + st.Name + "...")
	if err := beginEngine(ctx, exePath, st.Args, runDir, st.Mode == modeFull); err != nil {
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

	if st.Mode == modeFull {
		if procs, perr := names(ctx); perr == nil {
			if bad, _ := incompatible(ctx, procs); bad != "" {
				stopForce()
				return false, nil, 0, fmt.Errorf("Direct - compatibility guard stopped engine (%s)", bad)
			}
		}
	}

	probeProxy := ""
	if st.Mode == modeDriverless {
		probeProxy = driverlessProxyURL
	}

	after := checkAccessWithProxy(ctx, probeProxy)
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

	if st.Mode == modeFull && directSpeed.OK {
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
	if err := beginEngine(ctx, exePath, st.Args, runDir, st.Mode == modeFull); err != nil {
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
		return fmt.Errorf("selected engine (%s) exited immediately", st.Name)
	}
	return nil
}

func autoConnect(ctx context.Context, mode string, forceRescan bool) (string, string, error) {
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

	if mode == modeFull {
		if procs, err := names(ctx); err == nil {
			if bad, why := incompatible(ctx, procs); bad != "" {
				return "", "", fmt.Errorf("%s is active; switch to Vanguard-Safe mode or Direct (%s)", bad, why)
			}
			if (procs["goodbyedpi.exe"] || procs["winws.exe"]) && !running() {
				return "", "", fmt.Errorf("Another DPI engine process is running. Close it separately.")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}

	var directSpeed speedSample
	if mode == modeFull {
		logLine("Checking optional speed baseline...")
		directSpeed = speedCheck(ctx)
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		logLine("Direct speed: " + directSpeed.String())
		if !directSpeed.OK {
			logLine("Speed sample unavailable; continuing connection checks.")
		}
	}

	dataDir := appDataDir()
	beforeControlOK := controlOK(before)
	cfg := loadConfig()

	if !forceRescan {
		savedID := cfg.FullStrategyID
		if mode == modeDriverless {
			savedID = cfg.DriverlessStrategyID
		}
		if saved, ok := findStrategyByID(mode, savedID); ok {
			logLine("Trying saved strategy: " + saved.Name)
			okRun, after, _, err := tryStrategy(ctx, saved, dataDir, beforeOK, beforeControlOK, directSpeed)
			if err != nil {
				return "", "", err
			}
			if okRun {
				if mode == modeDriverless {
					if err := enableSystemProxy(driverlessProxyAddr); err != nil {
						stopForce()
						return "", "", err
					}
				}
				afterOK := 0
				for _, r := range after {
					if r.OK {
						afterOK++
					}
				}
				cfg.LastMode = mode
				_ = saveConfig(cfg)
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

	for _, cand := range strategiesForMode(mode) {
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
		return "", "", fmt.Errorf("No strategy improved HTTPS access without breaking Google control.")
	}

	if !bestRunning {
		setStatus("Activating " + bestStrategy.Name + "...")
		logLine("Activating best strategy: " + bestStrategy.Name)
		if err := launchFinalStrategy(ctx, *bestStrategy, dataDir); err != nil {
			stopForce()
			return "", "", err
		}
	}

	if mode == modeDriverless {
		if err := enableSystemProxy(driverlessProxyAddr); err != nil {
			stopForce()
			return "", "", err
		}
	}

	if mode == modeDriverless {
		cfg.DriverlessStrategyID = bestStrategy.ID
	} else {
		cfg.FullStrategyID = bestStrategy.ID
	}
	cfg.LastMode = mode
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

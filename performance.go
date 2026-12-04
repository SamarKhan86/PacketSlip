package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"time"
)

const speedSampleURL = "https://speed.cloudflare.com/__down?bytes=524288"

type speedSample struct {
	OK        bool
	Mbps      float64
	ElapsedMs int64
	Err       error
}

func (s speedSample) String() string {
	if !s.OK {
		return "sample unavailable"
	}
	return fmt.Sprintf("%.2f Mbps (512 KiB HTTPS sample, %d ms incl. handshake)", s.Mbps, s.ElapsedMs)
}

func speedCheck(ctx context.Context) speedSample {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	tr := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
	}

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, speedSampleURL, nil)
	if err != nil {
		return speedSample{Err: err}
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept-Encoding", "identity")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return speedSample{Err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return speedSample{Err: fmt.Errorf("HTTP %d", resp.StatusCode)}
	}

	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 2*1024*1024))
	elapsed := time.Since(start)
	if err != nil {
		return speedSample{Err: err}
	}
	if n <= 0 || elapsed <= 0 {
		return speedSample{Err: fmt.Errorf("empty sample")}
	}

	mbps := (float64(n) * 8.0) / (elapsed.Seconds() * 1_000_000.0)
	return speedSample{
		OK:        true,
		Mbps:      mbps,
		ElapsedMs: elapsed.Milliseconds(),
	}
}

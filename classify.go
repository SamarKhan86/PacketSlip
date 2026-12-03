package main

import (
	"fmt"
	"strings"
)

type probeResult struct {
	Name       string
	Host       string
	Path       string
	StatusCode int
	OK         bool
	Responded  bool
	Message    string
}

func classify(statusCode int) string {
	switch {
	case statusCode >= 200 && statusCode <= 299:
		return fmt.Sprintf("HTTP %d OK", statusCode)
	case statusCode >= 300 && statusCode <= 399:
		return fmt.Sprintf("HTTP %d REDIRECT (not followed)", statusCode)
	case statusCode == 401 || statusCode == 403 || statusCode == 451:
		return fmt.Sprintf("HTTP %d REACHED / ACCESS LIMITED", statusCode)
	default:
		return fmt.Sprintf("HTTP %d REACHED / ERROR", statusCode)
	}
}

func accessSummary(results []probeResult) (int, int, string) {
	okCount := 0
	respondedCount := 0
	lines := make([]string, 0, len(results)+2)
	for _, r := range results {
		if r.OK {
			okCount++
		}
		if r.Responded {
			respondedCount++
		}
		lines = append(lines, fmt.Sprintf("%s (%s): %s", r.Name, r.Host, r.Message))
	}
	var sb strings.Builder
	sb.WriteString(strings.Join(lines, "\r\n"))
	if len(lines) > 0 {
		sb.WriteString("\r\n")
	}
	sb.WriteString(fmt.Sprintf("%d/%d HTTPS endpoints returned 2xx; %d responded.\r\n", okCount, len(results), respondedCount))
	sb.WriteString("\r\nWebsite/API responses only; no proof of app login, voice, downloads or game UDP.\r\n")
	return okCount, respondedCount, sb.String()
}

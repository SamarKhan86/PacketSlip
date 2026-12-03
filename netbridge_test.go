package main

import (
	"os/exec"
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

func TestVerifyArchive(t *testing.T) {
	if verifyArchive(nil) {
		t.Fatal("verifyArchive(nil) should be false")
	}
	if verifyArchive([]byte("not-the-release-zip")) {
		t.Fatal("verifyArchive(invalid) should be false")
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

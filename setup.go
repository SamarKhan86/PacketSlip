package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	releaseURL     = "https://github.com/ValdikSS/GoodbyeDPI/releases/download/0.2.3rc3/goodbyedpi-0.2.3rc3-2.zip"
	releaseZipName = "goodbyedpi-0.2.3rc3-2.zip"
	releaseSHA256  = "37f96b32d050dadcc930a639eba68e1ccd57ed5c04a5f77dfca908f01905a4c5"
)

func verifyArchive(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == releaseSHA256
}

func fetchArchive(ctx context.Context, cacheDir string) ([]byte, error) {
	cachePath := filepath.Join(cacheDir, releaseZipName)
	if cached, err := os.ReadFile(cachePath); err == nil && verifyArchive(cached) {
		return cached, nil
	}

	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("unexpected release redirect")
			}
			host := strings.ToLower(req.URL.Hostname())
			if req.URL.Scheme != "https" || (host != "github.com" && !strings.HasSuffix(host, ".githubusercontent.com")) {
				return errors.New("unexpected release redirect")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("official engine download returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return nil, err
	}
	if !verifyArchive(data) {
		return nil, errors.New("release SHA-256 mismatch; nothing executed")
	}

	_ = os.MkdirAll(cacheDir, 0o755)
	_ = os.WriteFile(cachePath, data, 0o644)
	return data, nil
}

func unpackEngine(zipBytes []byte, destDir string) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return "", err
	}

	required := map[string]string{
		"goodbyedpi.exe":  "goodbyedpi.exe",
		"windivert.dll":   "WinDivert.dll",
		"windivert64.sys": "WinDivert64.sys",
	}
	extracted := make(map[string]bool, 3)

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}

	for _, f := range zr.File {
		clean := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.Contains(clean, ":") {
			return "", fmt.Errorf("invalid engine archive entry: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}

		lower := strings.ToLower(clean)
		if !strings.Contains(lower, "x86_64/") {
			continue
		}
		baseLower := strings.ToLower(filepath.Base(clean))
		outName, wanted := required[baseLower]
		if !wanted {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		content, err := io.ReadAll(io.LimitReader(rc, 16*1024*1024))
		rc.Close()
		if err != nil {
			return "", err
		}

		outPath := filepath.Join(destDir, outName)
		if err := os.WriteFile(outPath, content, 0o755); err != nil {
			return "", err
		}
		extracted[baseLower] = true
	}

	if !extracted["goodbyedpi.exe"] || !extracted["windivert.dll"] || !extracted["windivert64.sys"] {
		return "", errors.New("official archive is missing x64 engine files")
	}
	return filepath.Join(destDir, "goodbyedpi.exe"), nil
}

func snapshot(exePath string) (map[string]string, error) {
	if !strings.EqualFold(filepath.Base(exePath), "goodbyedpi.exe") {
		return nil, errors.New("select official goodbyedpi.exe")
	}

	dir := filepath.Dir(exePath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	hashes := make(map[string]string)
	hasDLL := false
	hasSYS := false

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if lower != "goodbyedpi.exe" && !strings.HasPrefix(lower, "windivert") {
			continue
		}
		if lower == "windivert.dll" {
			hasDLL = true
		}
		if lower == "windivert64.sys" || lower == "windivert32.sys" {
			hasSYS = true
		}
		full := filepath.Join(dir, e.Name())
		f, err := os.Open(full)
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		hashes[lower] = hex.EncodeToString(h.Sum(nil))
	}

	if hashes["goodbyedpi.exe"] == "" || !hasDLL || !hasSYS {
		return nil, errors.New("keep official EXE, DLL and driver together")
	}
	return hashes, nil
}

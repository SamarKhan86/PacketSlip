package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed assets/goodbyedpi/* assets/zapret/*
var embeddedEngines embed.FS

//go:embed assets/logo.png
var embeddedLogoPNG []byte

//go:embed assets/wintun/wintun.dll
var embeddedWintunDLL []byte

var engineMainExe = map[string]string{
	"goodbyedpi": "goodbyedpi.exe",
	"zapret":     "winws.exe",
}

func extractEmbeddedEngine(engine, destDir string) (string, error) {
	mainExe, ok := engineMainExe[engine]
	if !ok {
		return "", fmt.Errorf("unknown embedded engine: %s", engine)
	}
	srcDir := "assets/" + engine
	entries, err := fs.ReadDir(embeddedEngines, srcDir)
	if err != nil {
		return "", fmt.Errorf("read embedded %s: %w", engine, err)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}

	foundExe := false
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		data, err := embeddedEngines.ReadFile(srcDir + "/" + name)
		if err != nil {
			return "", err
		}
		outPath := filepath.Join(destDir, name)
		if err := os.WriteFile(outPath, data, 0o755); err != nil {
			return "", err
		}
		if name == mainExe {
			foundExe = true
		}
	}
	if !foundExe {
		return "", fmt.Errorf("embedded engine %s is missing %s", engine, mainExe)
	}
	return filepath.Join(destDir, mainExe), nil
}

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type appConfig struct {
	FullStrategyID       string `json:"full_strategy_id"`
	DriverlessStrategyID string `json:"driverless_strategy_id"`
	LastMode             string `json:"last_mode"`
	LastWarpEndpoint     string `json:"last_warp_endpoint"`
}

func configPath() string {
	return filepath.Join(appDataDir(), "config.json")
}

func loadConfigFrom(path string) appConfig {
	data, err := os.ReadFile(path)
	if err != nil {
		return appConfig{LastMode: modeFull}
	}
	var cfg appConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return appConfig{LastMode: modeFull}
	}
	if cfg.LastMode != modeFull && cfg.LastMode != modeDriverless {
		cfg.LastMode = modeFull
	}
	return cfg
}

func saveConfigTo(path string, cfg appConfig) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func loadConfig() appConfig {
	return loadConfigFrom(configPath())
}

func saveConfig(cfg appConfig) error {
	return saveConfigTo(configPath(), cfg)
}

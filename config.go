package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type appConfig struct {
	FullStrategyID   string `json:"full_strategy_id"`
	LastWarpEndpoint string `json:"last_warp_endpoint"`
}

func configPath() string {
	return filepath.Join(appDataDir(), "config.json")
}

func loadConfigFrom(path string) appConfig {
	data, err := os.ReadFile(path)
	if err != nil {
		return appConfig{}
	}
	var cfg appConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return appConfig{}
	}
	return cfg
}

func saveConfigTo(path string, cfg appConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

func loadConfig() appConfig {
	return loadConfigFrom(configPath())
}

func saveConfig(cfg appConfig) error {
	return saveConfigTo(configPath(), cfg)
}

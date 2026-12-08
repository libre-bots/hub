package main

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/libre-bots/hub/internal/store"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const maxWorkers = 64

type config struct {
	ListenAddr  string
	DatabaseURL string
	Key         []byte
	Workers     int
	DiscordURL  string
}

func loadConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (config, error) {
	cfg := config{ListenAddr: getenv("INBOUND_LISTEN_ADDR"), Workers: 4, DiscordURL: getenv("INBOUND_DISCORD_URL")}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}
	var err error
	if cfg.DatabaseURL, err = store.DatabaseURL(getenv, readFile); err != nil {
		return config{}, err
	}

	keyFile := getenv("INBOUND_KEY_FILE")
	if keyFile == "" {
		return config{}, fmt.Errorf("INBOUND_KEY_FILE: required")
	}
	content, err := readFile(keyFile)
	if err != nil {
		return config{}, fmt.Errorf("INBOUND_KEY_FILE: %w", err)
	}
	if cfg.Key, err = relay.ParseKey(content); err != nil {
		return config{}, fmt.Errorf("INBOUND_KEY_FILE: %w", err)
	}

	if raw := getenv("INBOUND_WORKERS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxWorkers {
			return config{}, fmt.Errorf("INBOUND_WORKERS: must be a number from 1 to %d", maxWorkers)
		}
		cfg.Workers = n
	}

	if cfg.DiscordURL != "" {
		u, err := url.Parse(cfg.DiscordURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" {
			return config{}, fmt.Errorf("INBOUND_DISCORD_URL: must be an http or https URL without a query")
		}
	}
	return cfg, nil
}

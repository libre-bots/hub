package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/libre-bots/hub/internal/tools/relay"
)

type config struct {
	ListenAddr  string
	DatabaseURL string
	Bots        map[string]string // bot name -> lower-case hex SHA-256 of its token
	Reflection  bool
	TLSCertFile string
	TLSKeyFile  string
	PublicURL   string // the relay's public base URL, without a trailing slash
	Key         []byte // encrypts the GitHub relay's webhook tokens and secrets
	HTTPAddr    string // empty: no HTTP listener and no relay
	Workers     int
	DiscordURL  string
}

const maxWorkers = 64

var (
	botName  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	tokenHex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func loadConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (config, error) {
	cfg := config{
		ListenAddr:  getenv("HUB_LISTEN_ADDR"),
		TLSCertFile: getenv("HUB_TLS_CERT_FILE"),
		TLSKeyFile:  getenv("HUB_TLS_KEY_FILE"),
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":50051"
	}

	url, urlFile := getenv("DATABASE_URL"), getenv("DATABASE_URL_FILE")
	switch {
	case url != "" && urlFile != "":
		return config{}, fmt.Errorf("DATABASE_URL: set either DATABASE_URL or DATABASE_URL_FILE, not both")
	case url == "" && urlFile == "":
		return config{}, fmt.Errorf("DATABASE_URL: set either DATABASE_URL or DATABASE_URL_FILE")
	case urlFile != "":
		content, err := readFile(urlFile)
		if err != nil {
			return config{}, fmt.Errorf("DATABASE_URL_FILE: %w", err)
		}
		url = strings.TrimSpace(string(content))
		if url == "" {
			return config{}, fmt.Errorf("DATABASE_URL_FILE: file is empty")
		}
	}
	cfg.DatabaseURL = url

	bots, err := parseBots(getenv("HUB_BOT_TOKENS"))
	if err != nil {
		return config{}, err
	}
	cfg.Bots = bots

	switch getenv("HUB_REFLECTION") {
	case "", "false":
	case "true":
		cfg.Reflection = true
	default:
		return config{}, fmt.Errorf("HUB_REFLECTION: must be true or false")
	}

	if cfg.TLSCertFile != "" && cfg.TLSKeyFile == "" {
		return config{}, fmt.Errorf("HUB_TLS_KEY_FILE: required when HUB_TLS_CERT_FILE is set")
	}
	if cfg.TLSKeyFile != "" && cfg.TLSCertFile == "" {
		return config{}, fmt.Errorf("HUB_TLS_CERT_FILE: required when HUB_TLS_KEY_FILE is set")
	}

	if raw := getenv("HUB_PUBLIC_URL"); raw != "" {
		if cfg.PublicURL, err = parseBaseURL("HUB_PUBLIC_URL", raw, false); err != nil {
			return config{}, err
		}
	}
	if keyFile := getenv("HUB_ENCRYPTION_KEY_FILE"); keyFile != "" {
		content, err := readFile(keyFile)
		if err != nil {
			return config{}, fmt.Errorf("HUB_ENCRYPTION_KEY_FILE: %w", err)
		}
		if cfg.Key, err = relay.ParseKey(content); err != nil {
			return config{}, fmt.Errorf("HUB_ENCRYPTION_KEY_FILE: %w", err)
		}
	}
	cfg.HTTPAddr = getenv("HUB_HTTP_ADDR")
	if _, tools := cfg.Bots[relay.Bot]; (tools || cfg.HTTPAddr != "") && (cfg.PublicURL == "" || cfg.Key == nil) {
		return config{}, fmt.Errorf("HUB_PUBLIC_URL and HUB_ENCRYPTION_KEY_FILE: required when HUB_BOT_TOKENS names the bot %s or HUB_HTTP_ADDR is set", relay.Bot)
	}

	cfg.Workers = 4
	if raw := getenv("HUB_RELAY_WORKERS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxWorkers {
			return config{}, fmt.Errorf("HUB_RELAY_WORKERS: must be a number from 1 to %d", maxWorkers)
		}
		cfg.Workers = n
	}
	if raw := getenv("HUB_DISCORD_API_URL"); raw != "" {
		if cfg.DiscordURL, err = parseBaseURL("HUB_DISCORD_API_URL", raw, true); err != nil {
			return config{}, err
		}
	}
	return cfg, nil
}

// parseBaseURL refuses a path unless withPath is set: the HTTP listener serves its routes at the root.
func parseBaseURL(name, raw string, withPath bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		strings.ContainsAny(raw, "?#") {
		return "", fmt.Errorf("%s: must be an http or https URL without a query or fragment", name)
	}
	if !withPath && strings.Trim(u.Path, "/") != "" {
		return "", fmt.Errorf("%s: must not have a path; the routes start at the root", name)
	}
	return strings.TrimRight(raw, "/"), nil
}

func parseBots(value string) (map[string]string, error) {
	bots := map[string]string{}
	if strings.TrimSpace(value) == "" {
		return bots, nil
	}
	owners := map[string]string{}
	for i, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		name, hash, ok := strings.Cut(entry, "=")
		if !ok {
			return nil, fmt.Errorf("HUB_BOT_TOKENS: entry %d has no =", i+1)
		}
		if !botName.MatchString(name) || name == "all" {
			return nil, fmt.Errorf("HUB_BOT_TOKENS: entry %d has an invalid bot name", i+1)
		}
		if !tokenHex.MatchString(hash) {
			return nil, fmt.Errorf("HUB_BOT_TOKENS: hash of bot %s is not 64 lower-case hex characters", name)
		}
		if _, dup := bots[name]; dup {
			return nil, fmt.Errorf("HUB_BOT_TOKENS: bot %s is listed twice", name)
		}
		if other, dup := owners[hash]; dup {
			return nil, fmt.Errorf("HUB_BOT_TOKENS: bot %s has the same hash as bot %s", name, other)
		}
		bots[name] = hash
		owners[hash] = name
	}
	return bots, nil
}

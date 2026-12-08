package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	key := strings.Repeat("0a", 32)
	files := map[string]string{"/run/secrets/key": key + "\n", "/run/secrets/db": "postgres://x\n", "/run/secrets/bad": "s3cret-short"}
	readFile := func(path string) ([]byte, error) {
		content, ok := files[path]
		if !ok {
			return nil, errors.New("not found")
		}
		return []byte(content), nil
	}
	base := func(extra map[string]string) map[string]string {
		env := map[string]string{"DATABASE_URL": "postgres://y", "INBOUND_KEY_FILE": "/run/secrets/key"}
		for k, v := range extra {
			env[k] = v
		}
		return env
	}

	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, cfg config)
		wantErr string
	}{
		{
			name: "defaults",
			env:  base(nil),
			check: func(t *testing.T, cfg config) {
				require.Equal(t, ":8080", cfg.ListenAddr)
				require.Equal(t, "postgres://y", cfg.DatabaseURL)
				require.Equal(t, 4, cfg.Workers)
				require.Empty(t, cfg.DiscordURL)
				require.Len(t, cfg.Key, 32)
			},
		},
		{
			name: "everything set",
			env: map[string]string{
				"DATABASE_URL_FILE": "/run/secrets/db", "INBOUND_KEY_FILE": "/run/secrets/key", "INBOUND_LISTEN_ADDR": ":9000",
				"INBOUND_WORKERS": "16", "INBOUND_DISCORD_URL": "http://proxy:8080/api/v10",
			},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, ":9000", cfg.ListenAddr)
				require.Equal(t, "postgres://x", cfg.DatabaseURL)
				require.Equal(t, 16, cfg.Workers)
				require.Equal(t, "http://proxy:8080/api/v10", cfg.DiscordURL)
			},
		},
		{name: "no database", env: map[string]string{"INBOUND_KEY_FILE": "/run/secrets/key"}, wantErr: "DATABASE_URL"},
		{name: "no key", env: map[string]string{"DATABASE_URL": "postgres://y"}, wantErr: "INBOUND_KEY_FILE: required"},
		{name: "key file missing", env: base(map[string]string{"INBOUND_KEY_FILE": "/missing"}), wantErr: "INBOUND_KEY_FILE"},
		{name: "key too short", env: base(map[string]string{"INBOUND_KEY_FILE": "/run/secrets/bad"}), wantErr: "INBOUND_KEY_FILE: the key"},
		{name: "no workers", env: base(map[string]string{"INBOUND_WORKERS": "0"}), wantErr: "INBOUND_WORKERS"},
		{name: "too many workers", env: base(map[string]string{"INBOUND_WORKERS": "65"}), wantErr: "INBOUND_WORKERS"},
		{name: "workers not a number", env: base(map[string]string{"INBOUND_WORKERS": "four"}), wantErr: "INBOUND_WORKERS"},
		{name: "discord url without scheme", env: base(map[string]string{"INBOUND_DISCORD_URL": "discord.com"}), wantErr: "INBOUND_DISCORD_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(func(key string) string { return tt.env[key] }, readFile)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.NotContains(t, err.Error(), "s3cret")
				return
			}
			require.NoError(t, err)
			tt.check(t, cfg)
		})
	}
}

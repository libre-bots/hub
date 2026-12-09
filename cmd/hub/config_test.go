package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	hashA = strings.Repeat("a", 64)
	hashB = strings.Repeat("b", 64)
)

func TestLoad(t *testing.T) {
	files := map[string]string{
		"/run/secrets/db":         "postgres://x\n",
		"/run/secrets/empty":      "",
		"/run/secrets/whitespace": " \n\t\n",
		"/run/secrets/key":        strings.Repeat("ab", 32) + "\n",
		"/run/secrets/short-key":  "s3cret-short-key",
	}
	readFile := func(path string) ([]byte, error) {
		content, ok := files[path]
		if !ok {
			return nil, errors.New("not found")
		}
		return []byte(content), nil
	}

	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, cfg config)
		wantErr string
	}{
		{
			name: "defaults",
			env:  map[string]string{"DATABASE_URL": "postgres://y"},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, ":50051", cfg.ListenAddr)
				require.Equal(t, "postgres://y", cfg.DatabaseURL)
				require.False(t, cfg.Reflection)
				require.Len(t, cfg.Bots, 0)
			},
		},
		{
			name: "database url from file",
			env:  map[string]string{"DATABASE_URL_FILE": "/run/secrets/db"},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, "postgres://x", cfg.DatabaseURL)
			},
		},
		{
			name:    "database url file unreadable",
			env:     map[string]string{"DATABASE_URL_FILE": "/missing"},
			wantErr: "DATABASE_URL_FILE",
		},
		{
			name:    "database url file empty",
			env:     map[string]string{"DATABASE_URL_FILE": "/run/secrets/empty"},
			wantErr: "DATABASE_URL_FILE: file is empty",
		},
		{
			name:    "database url file whitespace only",
			env:     map[string]string{"DATABASE_URL_FILE": "/run/secrets/whitespace"},
			wantErr: "DATABASE_URL_FILE: file is empty",
		},
		{
			name:    "both database url variables",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "DATABASE_URL_FILE": "/run/secrets/db"},
			wantErr: "DATABASE_URL",
		},
		{
			name:    "no database url",
			env:     map[string]string{},
			wantErr: "DATABASE_URL",
		},
		{
			name: "two bots",
			env: map[string]string{
				"DATABASE_URL":   "postgres://y",
				"HUB_BOT_TOKENS": "starboard=" + hashA + ", tickets=" + hashB,
			},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, map[string]string{"starboard": hashA, "tickets": hashB}, cfg.Bots)
			},
		},
		{
			name:    "bot name with upper case",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "All=" + hashA},
			wantErr: "HUB_BOT_TOKENS: entry 1 has an invalid bot name",
		},
		{
			name:    "bot name all",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "all=" + hashA},
			wantErr: "HUB_BOT_TOKENS: entry 1 has an invalid bot name",
		},
		{
			name:    "bot name too short",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "a=" + hashA},
			wantErr: "HUB_BOT_TOKENS: entry 1 has an invalid bot name",
		},
		{
			name:    "bot name starts with digit",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "1x=" + hashA},
			wantErr: "HUB_BOT_TOKENS: entry 1 has an invalid bot name",
		},
		{
			name:    "hash too short",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + hashA[:63]},
			wantErr: "alpha",
		},
		{
			name:    "hash with upper case",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + strings.Repeat("A", 64)},
			wantErr: "alpha",
		},
		{
			name:    "entry without equals sign",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha"},
			wantErr: "HUB_BOT_TOKENS",
		},
		{
			name:    "repeated name",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + hashA + ",alpha=" + hashB},
			wantErr: "alpha",
		},
		{
			name:    "repeated hash",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + hashA + ",beta=" + hashA},
			wantErr: "beta",
		},
		{
			name: "both tls variables",
			env: map[string]string{
				"DATABASE_URL": "postgres://y", "HUB_TLS_CERT_FILE": "/c.pem", "HUB_TLS_KEY_FILE": "/k.pem",
			},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, "/c.pem", cfg.TLSCertFile)
				require.Equal(t, "/k.pem", cfg.TLSKeyFile)
			},
		},
		{
			name:    "only tls cert",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_TLS_CERT_FILE": "/c.pem"},
			wantErr: "HUB_TLS_KEY_FILE",
		},
		{
			name:    "only tls key",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_TLS_KEY_FILE": "/k.pem"},
			wantErr: "HUB_TLS_CERT_FILE",
		},
		{
			name: "reflection true",
			env:  map[string]string{"DATABASE_URL": "postgres://y", "HUB_REFLECTION": "true"},
			check: func(t *testing.T, cfg config) {
				require.True(t, cfg.Reflection)
			},
		},
		{
			name: "inbound settings",
			env: map[string]string{
				"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org/",
				"HUB_ENCRYPTION_KEY_FILE": "/run/secrets/key", "HUB_BOT_TOKENS": "tools=" + hashA,
			},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, "https://relay.example.org", cfg.PublicURL)
				require.Equal(t, bytes.Repeat([]byte{0xab}, 32), cfg.Key)
			},
		},
		{
			name: "relay settings",
			env: map[string]string{
				"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org", "HUB_ENCRYPTION_KEY_FILE": "/run/secrets/key",
				"HUB_HTTP_ADDR": ":8080", "HUB_RELAY_WORKERS": "16", "HUB_DISCORD_API_URL": "http://proxy:8080/api/v10/",
			},
			check: func(t *testing.T, cfg config) {
				require.Equal(t, ":8080", cfg.HTTPAddr)
				require.Equal(t, 16, cfg.Workers)
				require.Equal(t, "http://proxy:8080/api/v10", cfg.DiscordURL)
			},
		},
		{
			name: "relay defaults",
			env:  map[string]string{"DATABASE_URL": "postgres://y"},
			check: func(t *testing.T, cfg config) {
				require.Empty(t, cfg.HTTPAddr)
				require.Equal(t, 4, cfg.Workers)
				require.Empty(t, cfg.DiscordURL)
			},
		},
		{
			name:    "http listener without relay settings",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_HTTP_ADDR": ":8080"},
			wantErr: "HUB_PUBLIC_URL and HUB_ENCRYPTION_KEY_FILE: required",
		},
		{
			name:    "no workers",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_RELAY_WORKERS": "0"},
			wantErr: "HUB_RELAY_WORKERS",
		},
		{
			name:    "too many workers",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_RELAY_WORKERS": "65"},
			wantErr: "HUB_RELAY_WORKERS",
		},
		{
			name:    "discord url without scheme",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_DISCORD_API_URL": "discord.com"},
			wantErr: "HUB_DISCORD_API_URL",
		},
		{
			name:    "tools without inbound settings",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "tools=" + hashA},
			wantErr: "HUB_PUBLIC_URL and HUB_ENCRYPTION_KEY_FILE: required",
		},
		{
			name: "tools without key",
			env: map[string]string{
				"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "tools=" + hashA, "HUB_PUBLIC_URL": "https://relay.example.org",
			},
			wantErr: "HUB_ENCRYPTION_KEY_FILE: required",
		},
		{
			name:    "public url without scheme",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "relay.example.org"},
			wantErr: "HUB_PUBLIC_URL",
		},
		{
			name:    "public url with a path",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://example.org/relay"},
			wantErr: "HUB_PUBLIC_URL: must not have a path",
		},
		{
			name:    "public url with an empty query",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org/?"},
			wantErr: "HUB_PUBLIC_URL: must be an http or https URL without a query or fragment",
		},
		{
			name:    "public url with an empty fragment",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org#"},
			wantErr: "HUB_PUBLIC_URL: must be an http or https URL without a query or fragment",
		},
		{
			name:    "public url with a fragment",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org/#top"},
			wantErr: "HUB_PUBLIC_URL",
		},
		{
			name:    "public url with query",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_PUBLIC_URL": "https://relay.example.org/?a=b"},
			wantErr: "HUB_PUBLIC_URL",
		},
		{
			name:    "key file missing",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_ENCRYPTION_KEY_FILE": "/missing"},
			wantErr: "HUB_ENCRYPTION_KEY_FILE",
		},
		{
			name:    "key too short",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_ENCRYPTION_KEY_FILE": "/run/secrets/short-key"},
			wantErr: "HUB_ENCRYPTION_KEY_FILE: the key must be 64 hex characters",
		},
		{
			name:    "reflection yes",
			env:     map[string]string{"DATABASE_URL": "postgres://y", "HUB_REFLECTION": "yes"},
			wantErr: "HUB_REFLECTION",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(func(key string) string { return tt.env[key] }, readFile)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, cfg)
		})
	}
}

func TestEntryWithoutEqualsSignIsNotEchoed(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + hashA + ", pasted-secret-token"}
	_, err := loadConfig(func(key string) string { return env[key] }, func(string) ([]byte, error) { return nil, errors.New("not found") })
	require.ErrorContains(t, err, "HUB_BOT_TOKENS: entry 2 has no =")
	require.NotContains(t, err.Error(), "pasted-secret-token")
}

func TestInvalidBotNameIsNotEchoed(t *testing.T) {
	token := "Ab3-" + strings.Repeat("xY9", 13)
	require.Len(t, token, 43)
	env := map[string]string{"DATABASE_URL": "postgres://y", "HUB_BOT_TOKENS": "alpha=" + hashA + ", " + token + "=" + hashB}
	_, err := loadConfig(func(key string) string { return env[key] }, func(string) ([]byte, error) { return nil, errors.New("not found") })
	require.ErrorContains(t, err, "HUB_BOT_TOKENS: entry 2 has an invalid bot name")
	require.NotContains(t, err.Error(), token)
}

func TestInvalidKeyIsNotEchoed(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://y", "HUB_ENCRYPTION_KEY_FILE": "/k"}
	_, err := loadConfig(func(key string) string { return env[key] }, func(string) ([]byte, error) { return []byte("s3cret-short-key"), nil })
	require.Error(t, err)
	require.NotContains(t, err.Error(), "s3cret")
}

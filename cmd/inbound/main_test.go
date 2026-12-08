package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := lis.Addr().String()
	require.NoError(t, lis.Close())
	return addr
}

func envOf(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestServeRelaysAPingToDiscordAndStopsCleanly(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var posted []string
	discord := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		posted = append(posted, r.URL.Path+"?"+r.URL.RawQuery+" "+r.Header.Get("User-Agent")+" "+string(body))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(discord.Close)

	key := relay.NewKey()
	keyFile := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(keyFile, []byte(key), 0o600))
	env := map[string]string{
		"DATABASE_URL": testkit.DatabaseURL(t), "INBOUND_KEY_FILE": keyFile, "INBOUND_LISTEN_ADDR": freeAddr(t),
		"INBOUND_DISCORD_URL": discord.URL + "/api/v10/",
	}
	pool, err := pgxpool.New(ctx, env["DATABASE_URL"])
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	rawKey, err := relay.ParseKey([]byte(key))
	require.NoError(t, err)
	box, err := relay.NewBox(rawKey)
	require.NoError(t, err)
	now := time.Now().UTC()
	_, err = pool.Exec(ctx, `INSERT INTO guilds (bot, guild_id, locale, member_count, counted_at, joined_at) VALUES ('tools', 4194304, 'en-US', 1, $1, $1)`, now)
	require.NoError(t, err)
	_, err = sqlc.New(pool).InsertGitHubConnection(ctx, sqlc.InsertGitHubConnectionParams{
		ID: "conn", GuildID: 4194304, ChannelID: 1, WebhookID: 77,
		WebhookToken: box.Seal([]byte("webhook-token"), relay.TokenName("conn")),
		Secret:       box.Seal([]byte("github-secret"), relay.SecretName("conn")),
		Filters:      []byte(`{}`), Now: now,
	})
	require.NoError(t, err)

	stderr := &syncBuffer{}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan int, 1)
	go func() { done <- run(runCtx, []string{"serve"}, envOf(env), io.Discard, stderr) }()
	t.Cleanup(cancel)
	require.Eventually(t, func() bool {
		return run(ctx, []string{"health"}, envOf(env), io.Discard, io.Discard) == 0
	}, 10*time.Second, 50*time.Millisecond)

	body, err := os.ReadFile("../../internal/inbound/render/testdata/ping.json")
	require.NoError(t, err)
	mac := hmac.New(sha256.New, []byte("github-secret"))
	mac.Write(body)
	req, err := http.NewRequest(http.MethodPost, "http://"+env["INBOUND_LISTEN_ADDR"]+"/github/conn", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "ping")
	req.Header.Set("X-GitHub-Delivery", "d-1")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(posted) == 1
	}, 10*time.Second, 20*time.Millisecond)
	assert.True(t, strings.HasPrefix(posted[0], "/api/v10/webhooks/77/webhook-token?with_components=true DiscordBot (https://github.com/libre-bots/hub, dev) "), posted[0])
	assert.Contains(t, posted[0], "Connected to")

	cancel()
	select {
	case code := <-done:
		assert.Equal(t, 0, code)
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return")
	}
	logs := stderr.String()
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), line)
		assert.NotEqual(t, "ERROR", entry["level"], line)
	}
	for _, secret := range []string{"webhook-token", "github-secret", key, env["DATABASE_URL"]} {
		assert.NotContains(t, logs, secret)
	}
	assert.Contains(t, logs, `"msg":"listening"`)
}

func TestAMissingKeyFails(t *testing.T) {
	var stderr bytes.Buffer
	env := map[string]string{"DATABASE_URL": "postgres://y"}
	assert.Equal(t, 1, run(context.Background(), []string{"serve"}, envOf(env), io.Discard, &stderr))
	assert.Equal(t, "inbound: INBOUND_KEY_FILE: required\n", stderr.String())
}

func TestUnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	assert.Equal(t, 2, run(context.Background(), []string{"nope"}, envOf(nil), io.Discard, &stderr))
	assert.Contains(t, stderr.String(), "usage")
	assert.Equal(t, 2, run(context.Background(), []string{"serve", "x"}, envOf(nil), io.Discard, &stderr))
}

func TestVersionPrintsVersion(t *testing.T) {
	var stdout bytes.Buffer
	require.Equal(t, 0, run(context.Background(), []string{"version"}, envOf(nil), &stdout, io.Discard))
	assert.Equal(t, "dev\n", stdout.String())
}

func TestHealthFailsWithoutAServer(t *testing.T) {
	env := map[string]string{"INBOUND_LISTEN_ADDR": freeAddr(t)}
	assert.Equal(t, 1, run(context.Background(), []string{"health"}, envOf(env), io.Discard, io.Discard))
}

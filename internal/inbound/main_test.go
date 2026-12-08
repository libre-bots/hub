package inbound

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	testGuild = 1 << 22
	secret    = "s3cret"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

type sent struct {
	webhook string
	token   string
	query   string
	body    []byte
	status  int
}

// fakeDiscord answers webhook executions with what respond returns, 204 when it is nil.
type fakeDiscord struct {
	server  *httptest.Server
	mu      sync.Mutex
	sent    []sent
	respond func(webhook string, n int) (int, http.Header, string)
}

func newFakeDiscord(t *testing.T) *fakeDiscord {
	t.Helper()
	d := &fakeDiscord{}
	d.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/webhooks/"), "/")
		body, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		n := 1
		for _, s := range d.sent {
			if s.webhook == parts[0] {
				n++
			}
		}
		respond := d.respond
		d.mu.Unlock()
		status, header, answer := http.StatusNoContent, http.Header{}, ""
		if respond != nil {
			status, header, answer = respond(parts[0], n)
		}
		d.mu.Lock()
		d.sent = append(d.sent, sent{webhook: parts[0], token: parts[1], query: r.URL.RawQuery, body: body, status: status})
		d.mu.Unlock()
		for k, v := range header {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(d.server.Close)
	return d
}

func (d *fakeDiscord) requests() []sent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]sent(nil), d.sent...)
}

type fixture struct {
	in      *Inbound
	pool    *pgxpool.Pool
	box     *relay.Box
	clock   *testkit.FakeClock
	discord *fakeDiscord
	url     string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	key, err := relay.ParseKey([]byte(relay.NewKey()))
	require.NoError(t, err)
	box, err := relay.NewBox(key)
	require.NoError(t, err)
	pool := testkit.NewPool(t)
	clock := testkit.NewClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	discord := newFakeDiscord(t)
	in := New(Options{Pool: pool, Box: box, Now: clock.Now, DiscordURL: discord.server.URL, Workers: 4, Poll: 10 * time.Millisecond})
	server := httptest.NewServer(in.Handler())
	t.Cleanup(server.Close)
	f := &fixture{in: in, pool: pool, box: box, clock: clock, discord: discord, url: server.URL}
	f.join(t, testGuild)
	return f
}

func (f *fixture) join(t *testing.T, guild int64) {
	t.Helper()
	_, err := f.pool.Exec(context.Background(), `
		INSERT INTO guilds (bot, guild_id, locale, member_count, counted_at, joined_at) VALUES ('tools', $1, 'en-US', 1, $2, $2)
		ON CONFLICT (bot, guild_id) DO UPDATE SET left_at = NULL`, guild, f.clock.Now())
	require.NoError(t, err)
}

// connect stores a connection the way the hub creates it, with webhook id webhook and token "token-<webhook>".
func (f *fixture) connect(t *testing.T, id string, webhook int64, filters relay.Filters) {
	t.Helper()
	encoded, err := json.Marshal(filters)
	require.NoError(t, err)
	_, err = sqlc.New(f.pool).InsertGitHubConnection(context.Background(), sqlc.InsertGitHubConnectionParams{
		ID:           id,
		GuildID:      testGuild,
		ChannelID:    10,
		WebhookID:    webhook,
		WebhookToken: f.box.Seal([]byte(tokenOf(webhook)), relay.TokenName(id)),
		Secret:       f.box.Seal([]byte(secret), relay.SecretName(id)),
		Filters:      encoded,
		Now:          f.clock.Now(),
	})
	require.NoError(t, err)
}

func tokenOf(webhook int64) string {
	return "token-" + strings.Repeat("x", int(webhook%7)+1)
}

func sign(body []byte, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

type delivery struct {
	event    string
	id       string
	body     []byte
	signWith string
}

func (f *fixture) deliver(t *testing.T, connection string, d delivery) (int, string) {
	t.Helper()
	status, answer, err := f.send(connection, d)
	require.NoError(t, err)
	return status, answer
}

// send is deliver for other goroutines than the test's own: it reports errors instead of failing the test.
func (f *fixture) send(connection string, d delivery) (int, string, error) {
	req, err := http.NewRequest(http.MethodPost, f.url+"/github/"+connection, bytes.NewReader(d.body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", d.event)
	req.Header.Set("X-GitHub-Delivery", d.id)
	key := d.signWith
	if key == "" {
		key = secret
	}
	req.Header.Set("X-Hub-Signature-256", sign(d.body, key))
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(answer), err
}

type sendResult struct {
	status int
	err    error
}

func (f *fixture) queue(t *testing.T, connection string, messages ...string) {
	t.Helper()
	for _, m := range messages {
		require.NoError(t, sqlc.New(f.pool).QueueGitHubMessage(context.Background(), sqlc.QueueGitHubMessageParams{
			ConnectionID: connection, Message: []byte(m), Now: f.clock.Now(),
		}))
	}
}

type queued struct {
	Message       string
	Attempts      int
	NextAttemptAt time.Time
}

func (f *fixture) queued(t *testing.T, connection string) []queued {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT message::text, attempts, next_attempt_at FROM tools_github_queue WHERE connection_id = $1 ORDER BY id`, connection)
	require.NoError(t, err)
	defer rows.Close()
	var out []queued
	for rows.Next() {
		var q queued
		require.NoError(t, rows.Scan(&q.Message, &q.Attempts, &q.NextAttemptAt))
		q.NextAttemptAt = q.NextAttemptAt.UTC()
		out = append(out, q)
	}
	require.NoError(t, rows.Err())
	return out
}

func (f *fixture) connection(t *testing.T, id string) sqlc.ToolsGithubConnection {
	t.Helper()
	var c sqlc.ToolsGithubConnection
	require.NoError(t, f.pool.QueryRow(context.Background(), `
		SELECT status, pause_reason, target_kind, target, last_delivery_at FROM tools_github_connections WHERE id = $1`, id).
		Scan(&c.Status, &c.PauseReason, &c.TargetKind, &c.Target, &c.LastDeliveryAt))
	return c
}

package inbound

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func payload(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("render/testdata/" + name + ".json")
	require.NoError(t, err)
	return body
}

func TestPingStoresTheTargetAndQueuesAMessage(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())

	status, answer := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
	require.Equal(t, http.StatusAccepted, status, answer)

	c := f.connection(t, "conn")
	require.Equal(t, sqlc.ToolsGithubStatusActive, c.Status)
	require.Equal(t, sqlc.ToolsGithubTargetKindRepository, *c.TargetKind)
	require.Equal(t, "Octocoders/Hello-World", *c.Target)
	require.Equal(t, f.clock.Now(), c.LastDeliveryAt.UTC())
	rows := f.queued(t, "conn")
	require.Len(t, rows, 1)
	require.Contains(t, rows[0].Message, "Connected to [Octocoders/Hello-World]")

	f.connect(t, "org", 2, relay.DefaultFilters())
	status, _ = f.deliver(t, "org", delivery{event: "ping", id: "d-2", body: payload(t, "ping-with-organization")})
	require.Equal(t, http.StatusAccepted, status)
	c = f.connection(t, "org")
	require.Equal(t, sqlc.ToolsGithubTargetKindOrganization, *c.TargetKind)
	require.Equal(t, "Octocoders", *c.Target)
}

func TestAPingWithAForgedNameStoresNothing(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	forged := changedPayload(t, "ping", func(p map[string]any) {
		p["repository"].(map[string]any)["full_name"] = "Octocoders/Hello](https://evil.example)"
	})

	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: forged})
	require.Equal(t, http.StatusBadRequest, status)
	c := f.connection(t, "conn")
	require.Equal(t, sqlc.ToolsGithubStatusWaitingForPing, c.Status)
	require.Nil(t, c.Target)
	require.Nil(t, c.LastDeliveryAt)
	require.Empty(t, f.queued(t, "conn"))

	status, _ = f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
	require.Equal(t, http.StatusAccepted, status)
}

func TestSignaturesAreChecked(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	body := payload(t, "issues-opened")

	status, _ := f.deliver(t, "conn", delivery{event: "issues", id: "d-1", body: body, signWith: "other"})
	require.Equal(t, http.StatusUnauthorized, status)

	for _, header := range []string{"", "sha256=", "sha256=zz", "sha1=" + strings.TrimPrefix(sign(body, secret), "sha256="), strings.TrimPrefix(sign(body, secret), "sha256=")} {
		req, err := http.NewRequest(http.MethodPost, f.url+"/github/conn", bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-GitHub-Event", "issues")
		req.Header.Set("X-GitHub-Delivery", "d-1")
		req.Header.Set("X-Hub-Signature-256", header)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, header)
	}
	require.Empty(t, f.queued(t, "conn"))
	require.Nil(t, f.connection(t, "conn").LastDeliveryAt)

	status, _ = f.deliver(t, "conn", delivery{event: "issues", id: "d-1", body: body})
	require.Equal(t, http.StatusAccepted, status)
}

func TestARotatedSecretRefusesTheOldOne(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET secret = $1 WHERE id = 'conn'",
		f.box.Seal([]byte("new"), relay.SecretName("conn")))
	require.NoError(t, err)

	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
	require.Equal(t, http.StatusUnauthorized, status)
	status, _ = f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping"), signWith: "new"})
	require.Equal(t, http.StatusAccepted, status)
}

func TestDuplicateDeliveriesAreAnsweredWithoutWork(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	d := delivery{event: "issues", id: "72d3162e-cc78-11e3-81ab-4c9367dc0958", body: payload(t, "issues-opened")}

	status, answer := f.deliver(t, "conn", d)
	require.Equal(t, http.StatusAccepted, status, answer)
	status, answer = f.deliver(t, "conn", d)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "duplicate\n", answer)
	require.Len(t, f.queued(t, "conn"), 1)

	f.connect(t, "other", 2, relay.DefaultFilters())
	status, _ = f.deliver(t, "other", d)
	require.Equal(t, http.StatusAccepted, status)
}

func TestEventsAreFilteredBeforeTheyAreQueued(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	labeled := changedPayload(t, "pull_request-opened", func(p map[string]any) { p["action"] = "labeled" })
	feature := changedPayload(t, "push-with-new-branch", func(p map[string]any) { p["ref"] = "refs/heads/feature" })
	edited := changedPayload(t, "issues-opened", func(p map[string]any) { p["action"] = "edited" })
	cases := []struct {
		event  string
		body   []byte
		status int
	}{
		{"issues", payload(t, "issues-opened"), http.StatusAccepted},
		{"issues", edited, http.StatusOK},
		{"pull_request", payload(t, "pull_request-opened"), http.StatusAccepted},
		{"pull_request", payload(t, "pull_request-reopened"), http.StatusOK},
		{"pull_request", labeled, http.StatusOK},
		{"push", payload(t, "push-with-new-branch"), http.StatusAccepted},
		{"push", feature, http.StatusOK},
		{"push", payload(t, "push"), http.StatusOK},
		{"release", payload(t, "release-published"), http.StatusAccepted},
		{"star", []byte(`{"action": "created"}`), http.StatusOK},
		{"workflow_run", []byte(`{"action": "completed"}`), http.StatusOK},
	}
	for i, tt := range cases {
		status, answer := f.deliver(t, "conn", delivery{event: tt.event, id: "d-" + string(rune('a'+i)), body: tt.body})
		require.Equal(t, tt.status, status, "%d %s %s", i, tt.event, answer)
	}
	require.Len(t, f.queued(t, "conn"), 4)
}

func TestUnknownPausedAndLeftConnectionsAreNotFound(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	d := delivery{event: "ping", id: "d-1", body: payload(t, "ping")}

	for _, id := range []string{"unknown", "a.b", strings.Repeat("a", 65)} {
		status, _ := f.deliver(t, id, d)
		require.Equal(t, http.StatusNotFound, status, id)
	}

	_, err := sqlc.New(f.pool).PauseGitHubConnection(context.Background(), sqlc.PauseGitHubConnectionParams{
		ConnectionID: "conn", WebhookRevision: 0, Kind: sqlc.ToolsGithubProblemKindWebhookGone, Now: f.clock.Now(),
	})
	require.NoError(t, err)
	status, _ := f.deliver(t, "conn", d)
	require.Equal(t, http.StatusNotFound, status)

	f.connect(t, "left", 2, relay.DefaultFilters())
	_, err = f.pool.Exec(context.Background(), "UPDATE guilds SET left_at = $1", f.clock.Now())
	require.NoError(t, err)
	status, _ = f.deliver(t, "left", d)
	require.Equal(t, http.StatusNotFound, status)
}

func TestMalformedDeliveriesAreRefused(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())

	status, _ := f.deliver(t, "conn", delivery{event: "issues", id: "", body: payload(t, "issues-opened")})
	require.Equal(t, http.StatusBadRequest, status)
	status, _ = f.deliver(t, "conn", delivery{event: "", id: "d-1", body: payload(t, "issues-opened")})
	require.Equal(t, http.StatusBadRequest, status)
	status, _ = f.deliver(t, "conn", delivery{event: "issues", id: "d-1", body: []byte(`{"issue": 5}`)})
	require.Equal(t, http.StatusBadRequest, status)
	status, _ = f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: []byte(`{}`)})
	require.Equal(t, http.StatusBadRequest, status)

	req, err := http.NewRequest(http.MethodPost, f.url+"/github/conn", strings.NewReader("payload=%7B%7D"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusUnsupportedMediaType, resp.StatusCode)

	resp, err = http.Get(f.url + "/github/conn")
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
	require.Empty(t, f.queued(t, "conn"))
}

func TestPayloadsAboveTheLimitAreRefused(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	body := append([]byte(`{"zen": "`), bytes.Repeat([]byte("a"), maxPayload)...)
	body = append(body, `"}`...)

	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: body})
	require.Equal(t, http.StatusRequestEntityTooLarge, status)
}

func TestManySmallDeliveriesAreAcceptedAtOnce(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	saved := queueWait
	queueWait = 50 * time.Millisecond
	t.Cleanup(func() { queueWait = saved })

	const n = maxAdmitted
	results := make(chan sendResult, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			status, _, err := f.send("conn", delivery{event: "issues", id: fmt.Sprintf("d-%d", i), body: payload(t, "issues-opened")})
			results <- sendResult{status, err}
		})
	}
	wg.Wait()
	close(results)
	for r := range results {
		require.NoError(t, r.err)
		require.Equal(t, http.StatusAccepted, r.status)
	}
	require.Len(t, f.queued(t, "conn"), n)
	require.EqualValues(t, bodyBudget, f.in.bodies.free)
}

func TestDeliveriesBeyondTheAdmissionLimitAreRefusedAtOnce(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	for range maxAdmitted {
		f.in.admitted <- struct{}{}
	}
	start := time.Now()
	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
	require.Equal(t, http.StatusServiceUnavailable, status)
	require.Less(t, time.Since(start), time.Second)

	<-f.in.admitted
	status, _ = f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
	require.Equal(t, http.StatusAccepted, status)
}

func TestALargeDeliveryWaitsForRoomAndIsRefusedWhenNoneComes(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	saved := queueWait
	queueWait = 200 * time.Millisecond
	t.Cleanup(func() { queueWait = saved })
	body := payload(t, "ping")
	require.NoError(t, f.in.bodies.reserve(context.Background(), bodyBudget-int64(len(body))+1))

	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: body})
	require.Equal(t, http.StatusServiceUnavailable, status)

	queueWait = 5 * time.Second
	done := make(chan sendResult, 1)
	go func() {
		status, _, err := f.send("conn", delivery{event: "ping", id: "d-1", body: body})
		done <- sendResult{status, err}
	}()
	select {
	case r := <-done:
		t.Fatalf("answered %d (%v) while the budget was full", r.status, r.err)
	case <-time.After(100 * time.Millisecond):
	}
	f.in.bodies.release(bodyBudget - int64(len(body)) + 1)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, http.StatusAccepted, r.status)
	case <-time.After(10 * time.Second):
		t.Fatal("the delivery did not finish")
	}
	require.EqualValues(t, bodyBudget, f.in.bodies.free)
}

func TestADeliveryWithoutALengthReservesAsItReads(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	body := payload(t, "ping")
	reader, writer := io.Pipe()
	go func() {
		_, _ = writer.Write(body)
		_ = writer.Close()
	}()
	req, err := http.NewRequest(http.MethodPost, f.url+"/github/conn", reader)
	require.NoError(t, err)
	req.TransferEncoding = []string{"chunked"}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "ping")
	req.Header.Set("X-GitHub-Delivery", "d-1")
	req.Header.Set("X-Hub-Signature-256", sign(body, secret))
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	require.EqualValues(t, bodyBudget, f.in.bodies.free)
}

func TestAPayloadAnnouncedAboveTheLimitIsRefusedAtOnce(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	req := httptest.NewRequest(http.MethodPost, "/github/conn", failingBody{t})
	req.ContentLength = maxPayload + 1
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	f.in.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	require.EqualValues(t, bodyBudget, f.in.bodies.free)
}

type failingBody struct{ t *testing.T }

func (b failingBody) Read([]byte) (int, error) {
	b.t.Error("the body was read")
	return 0, io.ErrUnexpectedEOF
}

func TestHealth(t *testing.T) {
	f := setup(t)
	resp, err := http.Get(f.url + "/healthz")
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func changedPayload(t *testing.T, name string, change func(map[string]any)) []byte {
	t.Helper()
	var p map[string]any
	require.NoError(t, json.Unmarshal(payload(t, name), &p))
	change(p)
	out, err := json.Marshal(p)
	require.NoError(t, err)
	return out
}

func TestFailedWorkflowRunsAreRelayedByDefault(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	failed := changedPayload(t, "workflow_run-completed", func(p map[string]any) {
		p["workflow_run"].(map[string]any)["conclusion"] = "failure"
	})

	status, _ := f.deliver(t, "conn", delivery{event: "workflow_run", id: "d-1", body: payload(t, "workflow_run-completed")})
	require.Equal(t, http.StatusOK, status)
	status, _ = f.deliver(t, "conn", delivery{event: "workflow_run", id: "d-2", body: failed})
	require.Equal(t, http.StatusAccepted, status)
	rows := f.queued(t, "conn")
	require.Len(t, rows, 1)
	require.Contains(t, rows[0].Message, "The workflow **test** failed on")
}

func TestASecretRotatedDuringADeliveryRefusesIt(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	ctx := context.Background()
	held, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, "SELECT 1 FROM tools_github_connections WHERE id = 'conn' FOR UPDATE")
	require.NoError(t, err)

	done := make(chan sendResult, 1)
	go func() {
		status, _, err := f.send("conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping")})
		done <- sendResult{status, err}
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%LockGitHubConnectionSecret%')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	_, err = held.Exec(ctx, "UPDATE tools_github_connections SET secret = $1 WHERE id = 'conn'",
		f.box.Seal([]byte("rotated"), relay.SecretName("conn")))
	require.NoError(t, err)
	require.NoError(t, held.Commit(ctx))

	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, http.StatusUnauthorized, r.status)
	case <-time.After(10 * time.Second):
		t.Fatal("the delivery did not finish")
	}
	require.Empty(t, f.queued(t, "conn"))
	status, _ := f.deliver(t, "conn", delivery{event: "ping", id: "d-1", body: payload(t, "ping"), signWith: "rotated"})
	require.Equal(t, http.StatusAccepted, status)
}

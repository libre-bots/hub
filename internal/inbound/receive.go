package inbound

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/libre-bots/hub/internal/inbound/render"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

var (
	errBudget        = errors.New("no room for the payload")
	errGone          = errors.New("the connection is gone")
	errSecretChanged = errors.New("the secret changed")
)

// requestLimit bounds how long a delivery may wait for the database, so that it cannot hold a connection forever.
const requestLimit = time.Minute

// GitHub delivers no payload larger than 25 MB, and a push lists up to 2048 commits, so a smaller limit would refuse
// real deliveries; the connection is looked up first, so only a known URL can make the program read that much.
const maxPayload = 25 << 20

var (
	connectionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	deliveryID   = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)
	eventName    = regexp.MustCompile(`^[a-z_]{1,64}$`)
)

func (in *Inbound) receive(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), requestLimit)
	defer cancel()
	id := r.PathValue("id")
	if !connectionID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	select {
	case in.admitted <- struct{}{}:
		defer func() { <-in.admitted }()
	default:
		http.Error(w, "busy, try again", http.StatusServiceUnavailable)
		return
	}
	q := sqlc.New(in.o.Pool)
	conn, err := q.GetGitHubConnectionForDelivery(ctx, sqlc.GetGitHubConnectionForDeliveryParams{Bot: relay.Bot, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && conn.Status == sqlc.ToolsGithubStatusPaused) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		in.fail(w, "load the connection", id, err)
		return
	}
	if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType != "application/json" {
		http.Error(w, "send application/json", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > maxPayload {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	waitCtx, stopWaiting := context.WithTimeout(ctx, queueWait)
	defer stopWaiting()
	var reader io.Reader = http.MaxBytesReader(w, r.Body, maxPayload)
	var reserved int64
	if r.ContentLength >= 0 {
		if err := in.bodies.reserve(waitCtx, r.ContentLength); err != nil {
			http.Error(w, "busy, try again", http.StatusServiceUnavailable)
			return
		}
		reserved = r.ContentLength
	} else {
		chunked := &reservingReader{ctx: waitCtx, budget: in.bodies, r: reader}
		defer func() { in.bodies.release(chunked.reserved) }()
		reader = chunked
	}
	defer in.bodies.release(reserved)
	body, err := io.ReadAll(reader)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	case errors.Is(err, errBudget):
		http.Error(w, "busy, try again", http.StatusServiceUnavailable)
		return
	case err != nil:
		http.Error(w, "cannot read the payload", http.StatusBadRequest)
		return
	}
	secret, err := in.o.Box.Open(conn.Secret, relay.SecretName(id))
	if err != nil {
		in.fail(w, "open the secret", id, err)
		return
	}
	if !signedWith(secret, body, r.Header.Get("X-Hub-Signature-256")) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	delivery, event := r.Header.Get("X-GitHub-Delivery"), r.Header.Get("X-GitHub-Event")
	if !deliveryID.MatchString(delivery) || !eventName.MatchString(event) {
		http.Error(w, "missing X-GitHub-Delivery or X-GitHub-Event", http.StatusBadRequest)
		return
	}
	seen, err := q.GitHubDeliveryExists(ctx, sqlc.GitHubDeliveryExistsParams{ConnectionID: id, DeliveryID: delivery})
	if err != nil {
		in.fail(w, "check the delivery", id, err)
		return
	}
	if seen {
		_, _ = io.WriteString(w, "duplicate\n")
		return
	}

	var (
		message *render.Message
		ping    *render.Ping
	)
	if event == "ping" {
		p, err := render.ParsePing(body)
		if err != nil {
			http.Error(w, "unreadable ping", http.StatusBadRequest)
			return
		}
		rendered := p.Render()
		ping, message = &p, &rendered
	} else {
		parsed, err := render.Parse(event, body)
		if err != nil {
			http.Error(w, "unreadable payload", http.StatusBadRequest)
			return
		}
		var filters relay.Filters
		if err := json.Unmarshal(conn.Filters, &filters); err != nil {
			in.fail(w, "read the filters", id, err)
			return
		}
		if parsed != nil && passes(filters, event, parsed.Facts()) {
			rendered := parsed.Render()
			message = &rendered
		}
	}
	var encoded []byte
	if message != nil {
		if encoded, err = json.Marshal(message); err != nil {
			in.fail(w, "encode the message", id, err)
			return
		}
	}

	duplicate := false
	err = pgx.BeginFunc(ctx, in.o.Pool, func(tx pgx.Tx) error {
		q, now := sqlc.New(tx), in.o.Now()
		// A rotation between the check above and now must not let the old secret through.
		current, err := q.LockGitHubConnectionSecret(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errGone
		}
		if err != nil {
			return err
		}
		if !bytes.Equal(current, conn.Secret) {
			return errSecretChanged
		}
		added, err := q.InsertGitHubDelivery(ctx, sqlc.InsertGitHubDeliveryParams{ConnectionID: id, DeliveryID: delivery, Now: now})
		if err != nil || added == 0 {
			duplicate = err == nil
			return err
		}
		if err := q.TouchGitHubConnection(ctx, sqlc.TouchGitHubConnectionParams{ID: id, Now: now}); err != nil {
			return err
		}
		if ping != nil {
			kind := sqlc.ToolsGithubTargetKind(ping.Kind)
			err := q.SetGitHubConnectionTarget(ctx, sqlc.SetGitHubConnectionTargetParams{ID: id, TargetKind: &kind, Target: &ping.Target, Now: now})
			if err != nil {
				return err
			}
		}
		if encoded == nil {
			return nil
		}
		return q.QueueGitHubMessage(ctx, sqlc.QueueGitHubMessageParams{ConnectionID: id, Message: encoded, Now: now})
	})
	switch {
	case errors.Is(err, errGone):
		http.NotFound(w, r)
	case errors.Is(err, errSecretChanged):
		http.Error(w, "invalid signature", http.StatusUnauthorized)
	case err != nil:
		in.fail(w, "record the delivery", id, err)
	case duplicate:
		_, _ = io.WriteString(w, "duplicate\n")
	case encoded == nil:
		_, _ = io.WriteString(w, "ignored\n")
	default:
		select {
		case in.wake <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "queued\n")
	}
}

func signedWith(secret, body []byte, header string) bool {
	given, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil || !strings.HasPrefix(header, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), given)
}

func (in *Inbound) fail(w http.ResponseWriter, what, connectionID string, err error) {
	in.o.Logger.Error("cannot "+what, "connection", connectionID, "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

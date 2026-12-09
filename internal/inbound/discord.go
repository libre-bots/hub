package inbound

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

type outcomeKind int

const (
	failed outcomeKind = iota
	delivered
	refused
	rateLimited
	gone
)

type outcome struct {
	kind   outcomeKind
	status int
	wait   time.Duration
	global bool
}

const defaultRateLimitWait = 5 * time.Second

// post executes the webhook; the URL holds the token, so neither it nor an error that quotes it is logged.
func (in *Inbound) post(ctx context.Context, webhookID int64, token string, message []byte) outcome {
	url := in.o.DiscordURL + "/webhooks/" + strconv.FormatInt(webhookID, 10) + "/" + token + "?with_components=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(message))
	if err != nil {
		return outcome{kind: failed}
	}
	req.Header.Set("Content-Type", "application/json")
	if in.o.UserAgent != "" {
		req.Header.Set("User-Agent", in.o.UserAgent)
	}
	resp, err := in.o.Client.Do(req)
	if err != nil {
		return outcome{kind: failed}
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	result := outcome{status: resp.StatusCode}
	switch code := resp.StatusCode; {
	case code >= 200 && code < 300:
		result.kind = delivered
	case code == http.StatusTooManyRequests:
		result.kind = rateLimited
		result.wait, result.global = rateLimit(resp.Header, body)
	case code == http.StatusUnauthorized || code == http.StatusNotFound:
		result.kind = gone
	case code >= 500:
		result.kind = failed
	default:
		result.kind = refused
	}
	return result
}

func rateLimit(header http.Header, body []byte) (time.Duration, bool) {
	var limit struct {
		RetryAfter float64 `json:"retry_after"`
		Global     bool    `json:"global"`
	}
	_ = json.Unmarshal(body, &limit)
	global := limit.Global || header.Get("X-RateLimit-Global") == "true"
	seconds := limit.RetryAfter
	if seconds <= 0 {
		seconds, _ = strconv.ParseFloat(header.Get("Retry-After"), 64)
	}
	if seconds <= 0 {
		return defaultRateLimitWait, global
	}
	return time.Duration(seconds * float64(time.Second)), global
}

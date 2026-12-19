package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/silent9669/tsunagi/internal/provider"
	"github.com/silent9669/tsunagi/internal/router"
	"github.com/silent9669/tsunagi/internal/tui/app"
)

// probeEndpoint is where one model's capability probe goes: the provider's
// own API in the dialect it speaks.
func probeEndpoint(p provider.Provider) string {
	base := strings.TrimRight(p.BaseURL, "/")
	if p.Dialect == provider.Anthropic {
		return base + "/v1/messages"
	}
	if p.Dialect == provider.OpenAIResponses {
		return base + "/responses"
	}
	return base + "/chat/completions"
}

// probesFor reports which probe to use on the model list: providers that
// speak the Anthropic dialect accept an /v1/messages probe, the rest take a
// normal chat probe.
func probeBody(p provider.Provider, model string) []byte {
	tools := []any{map[string]any{
		"name":        "echo",
		"description": "Echo some text",
		"input_schema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"text": map[string]any{"type": "string"}},
			"required":   []string{"text"},
		},
	}}
	var body any
	switch p.Dialect {
	case provider.OpenAIChat:
		body = map[string]any{
			"model": model, "max_tokens": 24, "stream": false,
			"messages": []any{map[string]any{"role": "user", "content": "Reply with the single word: ok"}},
			"tools": []any{map[string]any{"type": "function", "function": map[string]any{
				"name": "echo", "description": "Echo some text",
				"parameters": tools[0].(map[string]any)["input_schema"],
			}}},
		}
	case provider.OpenAIResponses:
		body = map[string]any{
			"model": model, "max_output_tokens": 24, "stream": false, "store": false,
			"input": []any{map[string]any{"role": "user", "content": "Reply with the single word: ok"}},
			"tools": []any{map[string]any{"type": "function", "name": "echo", "description": "Echo some text",
				"parameters": tools[0].(map[string]any)["input_schema"]}},
		}
	default:
		body = map[string]any{
			"model": model, "max_tokens": 24, "stream": false,
			"messages": []any{map[string]any{"role": "user", "content": "Reply with the single word: ok"}},
			"tools":    tools,
		}
	}
	b, _ := json.Marshal(body)
	return b
}

// probeTimeout is generous because a slow model is not a broken one: the
// answer is cached, so one slow probe costs a wait once and not again. At 20
// seconds the slowest models timed out and stayed "unverified" for a week.
const probeTimeout = 60 * time.Second

// probeOne sends one 24-token tool-carrying request and classifies what came
// back, with when a transient answer may be asked again. It never logs or
// returns the key.
//
//	verified  the model answered with tools available
//	no tools  the model answered, but the endpoint refused the tool schema
//	blocked   the key is not entitled to the model, or the model does not exist
//	transient asked, and no answer that settles it came back: rate limited,
//	          the provider failed, or it could not be reached
func probeOne(ctx context.Context, p provider.Provider, key, model string) (app.Verify, string, time.Time) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, probeEndpoint(p), bytes.NewReader(probeBody(p, model)))
	if err != nil {
		return app.Transient, "", transientRetry(0)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	if key != "" {
		if p.AuthHeader != "" {
			req.Header.Set(p.AuthHeader, key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	client := &http.Client{Timeout: probeTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // a key must not follow a redirect
	}}
	if p.Untrusted {
		client.Transport = router.GuardedTransport()
	}
	resp, err := client.Do(req)
	if err != nil {
		// A cancelled probe is not an answer about the model: leave no
		// retry time, so the sweep does not store one for it.
		if ctx.Err() != nil {
			return app.Transient, "", time.Time{}
		}
		return app.Transient, "could not reach the provider", transientRetry(0)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	msg := strings.TrimSpace(errorMessage(body))
	switch {
	case resp.StatusCode == http.StatusOK:
		return app.Verified, "", time.Time{}
	case needsSignIn(msg):
		// Some providers (Kilo's free models among them) answer a model
		// that needs an account with this wording. It is not a tier block:
		// signing in and adding a key makes the model usable.
		return app.SignIn, reasonOr(msg, "sign in to use this model"), time.Time{}
	case resp.StatusCode == http.StatusUnauthorized:
		return app.Blocked, reasonOr(msg, "the key was rejected"), time.Time{}
	case resp.StatusCode == http.StatusTooManyRequests:
		secs := 0
		if s := strings.TrimSpace(resp.Header.Get("Retry-After")); s != "" {
			if n, err := strconv.Atoi(s); err == nil {
				secs = n
			}
		}
		return app.Transient, "rate limited; asked again after the wait", transientRetry(secs)
	case resp.StatusCode >= 500:
		return app.Transient, "the provider failed; asked again later", transientRetry(0)
	case mentionsAny(msg, "tool", "function"):
		return app.NoTools, reasonOr(msg, "this model does not accept tool calls"), time.Time{}
	case resp.StatusCode == http.StatusNotFound:
		return app.Blocked, reasonOr(msg, "the model is not available to this key"), time.Time{}
	case mentionsAny(msg, "model", "tier", "plan", "subscription", "not allowed", "permission", "entitle"):
		return app.Blocked, reasonOr(msg, "this key's tier does not include it"), time.Time{}
	}
	return app.Transient, reasonOr(msg, "no answer; asked again later"), transientRetry(0)
}

// transientRetry is when a transient answer may be asked again: the
// provider's own Retry-After when it gave one, held inside retryMin and
// retryMax.
func transientRetry(retryAfterSecs int) time.Time {
	wait := retryMin
	if retryAfterSecs > 0 {
		wait = time.Duration(retryAfterSecs) * time.Second
	}
	return time.Now().Add(min(max(wait, retryMin), retryMax))
}

// reasonOr prefers the provider's own words, so a blocked row says what the
// provider said rather than what tsunagi guessed. Very long messages are cut,
// because the note is one short column.
func reasonOr(msg, fallback string) string {
	// A provider's error body is untrusted text that ends up on screen and in
	// the cache file, so no control character survives: an ESC sequence in a
	// note would run in the terminal that drew it.
	msg = stripEscapes(msg)
	var b strings.Builder
	for _, r := range msg {
		switch {
		case r == '\t' || r == ' ':
			b.WriteRune(' ')
		case unicode.IsPrint(r):
			// IsPrint excludes C0, DEL, C1 and the format characters that
			// terminals act on, without keeping any sequence's payload.
			b.WriteRune(r)
		}
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	if clean == "" {
		return fallback
	}
	if r := []rune(clean); len(r) > 90 {
		return string(r[:89]) + "…"
	}
	return clean
}

// stripEscapes removes whole escape sequences, not just their introducer:
// dropping an ESC from "]0;title" would leave "0;title" that a rebuilt
// sequence could still use. CSI (ESC [ … final), OSC (ESC ] … BEL or ST) and
// the single-character forms all go.
func stripEscapes(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\x1b' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch {
		case s[i] >= 0x20 && s[i] <= 0x2f:
			// An intermediate byte: ESC ( B and friends are three bytes.
			for i++; i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f; i++ {
			}
		case s[i] == '[':
			for i++; i < len(s); i++ {
				if s[i] >= 0x40 && s[i] <= 0x7e {
					break
				}
			}
		case s[i] == ']' || s[i] == 'P' || s[i] == 'X' || s[i] == '^' || s[i] == '_':
			for i++; i < len(s); i++ {
				if s[i] == 0x07 {
					break
				}
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i++
					break
				}
			}
		}
	}
	return b.String()
}

// errorMessage pulls the provider's own words out of an error body, so the
// cached note explains a block instead of restating ours.
func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil {
		if e.Error.Message != "" {
			return e.Error.Message
		}
		if e.Message != "" {
			return e.Message
		}
	}
	return string(body)
}

// needsSignIn reports whether a provider's message says a signed-in account
// is needed. It is shared by the probe and by reading a cached answer, so
// an older cache that recorded such a message as not-on-tier becomes the
// sign-in state too.
func needsSignIn(msg string) bool {
	return mentionsAny(msg, "sign in", "sign-in", "signin", "log in", "login", "authenticate", "not authenticated")
}

func mentionsAny(s string, words ...string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

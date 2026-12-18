package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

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

// probeOne sends one 24-token tool-carrying request and classifies what came
// back. It never logs or returns the key.
//
//	verified  the model answered with tools available
//	no tools  the model answered, but the endpoint refused the tool schema
//	blocked   the key is not entitled to the model, or the model does not exist
func probeOne(ctx context.Context, p provider.Provider, key, model string) (app.Verify, string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, probeEndpoint(p), bytes.NewReader(probeBody(p, model)))
	if err != nil {
		return app.Unverified, ""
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
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // a key must not follow a redirect
	}}
	if p.Untrusted {
		client.Transport = router.GuardedTransport()
	}
	resp, err := client.Do(req)
	if err != nil {
		return app.Unverified, "could not reach the provider"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	msg := strings.TrimSpace(errorMessage(body))
	switch {
	case resp.StatusCode == http.StatusOK:
		return app.Verified, ""
	case resp.StatusCode == http.StatusUnauthorized:
		return app.Blocked, reasonOr(msg, "the key was rejected")
	case resp.StatusCode == http.StatusTooManyRequests:
		return app.Unverified, reasonOr(msg, "rate limited; try refresh later")
	case resp.StatusCode >= 500:
		return app.Unverified, "the provider failed; try refresh later"
	case mentionsAny(msg, "tool", "function"):
		return app.NoTools, reasonOr(msg, "this model does not accept tool calls")
	case resp.StatusCode == http.StatusNotFound:
		return app.Blocked, reasonOr(msg, "the model is not available to this key")
	case mentionsAny(msg, "model", "tier", "plan", "subscription", "not allowed", "permission", "entitle"):
		return app.Blocked, reasonOr(msg, "this key's tier does not include it")
	}
	return app.Unverified, reasonOr(msg, "unexpected answer; try refresh later")
}

// reasonOr prefers the provider's own words, so a blocked row says what the
// provider said rather than what tsunagi guessed. Very long messages are cut,
// because the note is one short column.
func reasonOr(msg, fallback string) string {
	msg = strings.Join(strings.Fields(msg), " ")
	if msg == "" {
		return fallback
	}
	if len(msg) > 90 {
		msg = msg[:89] + "…"
	}
	return msg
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

func mentionsAny(s string, words ...string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

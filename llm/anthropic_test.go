package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

type capturedMessage struct {
	body map[string]any
	beta string
	key  string
}

// messagesStub serves a canned /v1/messages response and records the request.
func messagesStub(t *testing.T, model, response string) (Config, *capturedMessage) {
	t.Helper()
	got := &capturedMessage{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &got.body))
		got.beta = r.Header.Get("anthropic-beta")
		got.key = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)

	return Config{Provider: ProviderAnthropic, BaseURL: server.URL, Model: model, APIKey: "test-key"}, got
}

func messageBody(stopReason, text string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":"` + stopReason +
		`","content":[{"type":"text","text":` + jsonString(text) + `}],"usage":{"input_tokens":1,"output_tokens":7}}`
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestResolveBaseURLAnthropicPreset(t *testing.T) {
	got, err := Config{Provider: ProviderAnthropic}.resolveBaseURL()
	require.NoError(t, err)
	require.Equal(t, "https://api.anthropic.com", got)
}

func TestAnthropicCompleteReturnsText(t *testing.T) {
	cfg, got := messagesStub(t, "claude-opus-5-5", messageBody("end_turn", " api\ndev "))
	client, err := New(cfg)
	require.NoError(t, err)

	text, err := client.Complete(context.Background(), Request{System: "be brief", Prompt: "words?"})
	require.NoError(t, err)
	require.Equal(t, "api\ndev", text)
	require.Equal(t, "claude-opus-5-5", got.body["model"])
	require.Equal(t, "Bearer test-key", got.key)
	require.Equal(t, "be brief", got.body["system"].([]any)[0].(map[string]any)["text"])
	require.Equal(t, "default", got.body["fallbacks"])
	require.Contains(t, got.beta, "server-side-fallback-2026-07-01")
}

func TestAnthropicOmitsFallbacksForOtherModels(t *testing.T) {
	cfg, got := messagesStub(t, "claude-haiku-5-5", messageBody("end_turn", "ok"))
	client, err := New(cfg)
	require.NoError(t, err)

	_, err = client.Complete(context.Background(), Request{Prompt: "hi"})
	require.NoError(t, err)
	require.NotContains(t, got.body, "fallbacks")
	require.NotContains(t, got.beta, "server-side-fallback")
}

func TestAnthropicJSONFormatAsksInSystemPrompt(t *testing.T) {
	cfg, got := messagesStub(t, "claude-haiku-5-5", messageBody("end_turn", "[]"))
	client, err := New(cfg)
	require.NoError(t, err)

	_, err = client.Complete(context.Background(), Request{Prompt: "list", Format: Format{JSON: true}})
	require.NoError(t, err)
	require.Contains(t, got.body["system"].([]any)[0].(map[string]any)["text"], "single JSON value")
}

func TestAnthropicRefusalIsAnError(t *testing.T) {
	body := `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":"refusal",` +
		`"stop_details":{"type":"refusal","category":"cyber","explanation":"declined"},"content":[],"usage":{"input_tokens":1,"output_tokens":0}}`
	cfg, _ := messagesStub(t, "claude-haiku-5-5", body)
	client, err := New(cfg)
	require.NoError(t, err)

	_, err = client.Complete(context.Background(), Request{Prompt: "hi"})
	require.ErrorContains(t, err, "refused the request (cyber): declined")
}

func TestAnthropicTruncationIsAnError(t *testing.T) {
	cfg, _ := messagesStub(t, "claude-haiku-5-5", messageBody("max_tokens", "partial"))
	client, err := New(cfg)
	require.NoError(t, err)

	_, err = client.Complete(context.Background(), Request{Prompt: "hi"})
	require.ErrorContains(t, err, "truncated after 7 tokens")
}

func TestAnthropicFallbackKeepsOnlyFinalAnswer(t *testing.T) {
	body := `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":"end_turn","content":[` +
		`{"type":"text","text":"I can't help with that."},` +
		`{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-5"},"trigger":{"type":"refusal","category":"cyber"}},` +
		`{"type":"text","text":"Still no."},` +
		`{"type":"fallback","from":{"model":"claude-opus-5"},"to":{"model":"claude-sonnet-5-5"},"trigger":{"type":"refusal","category":null}},` +
		`{"type":"text","text":"{\"ok\":true}"}` +
		`],"usage":{"input_tokens":1,"output_tokens":7}}`
	cfg, _ := messagesStub(t, "claude-opus-5-5", body)
	client, err := New(cfg)
	require.NoError(t, err)

	text, err := client.Complete(context.Background(), Request{Prompt: "hi", Format: Format{JSON: true}})
	require.NoError(t, err)
	require.Equal(t, `{"ok":true}`, text)
}

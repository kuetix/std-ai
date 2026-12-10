package transitions

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Current OpenAI chat models reject `max_tokens` and require `max_completion_tokens`; Anthropic still
// uses `max_tokens`.
func TestProviderRequestTokenParameters(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		if r.URL.Path == "/v1/messages" {
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	tr := &promptTransitions{}

	if r := tr.OpenAI("hi", "gpt-test", "key", srv.URL, "", 0, 321, nil); r.Error != nil {
		t.Fatal(r.Error)
	}
	if body["max_completion_tokens"] != float64(321) {
		t.Fatalf("OpenAI must send max_completion_tokens, got %v", body)
	}
	if _, has := body["max_tokens"]; has {
		t.Fatalf("OpenAI must not send max_tokens, got %v", body)
	}

	if r := tr.Anthropic("hi", "claude-test", "key", srv.URL, "", 0, 321, nil); r.Error != nil {
		t.Fatal(r.Error)
	}
	if body["max_tokens"] != float64(321) {
		t.Fatalf("Anthropic must keep max_tokens, got %v", body)
	}
}

package transitions

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExternalHTTP(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("unexpected method: %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	transition := &externalTransitions{}
	result := transition.HTTP(http.MethodPost, server.URL, map[string]interface{}{"X-Test": "1"}, nil, map[string]interface{}{"hello": "world"}, 5)
	if !result.Success {
		t.Fatalf("expected success, got error: %v", result.Error)
	}

	response, ok := result.Response.(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected response type: %#v", result.Response)
	}
	body, ok := response["body"].(map[string]interface{})
	if !ok || body["ok"] != true {
		t.Fatalf("unexpected body: %#v", response["body"])
	}
}

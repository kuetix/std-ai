package transitions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const claudeOKJSON = `{"type":"result","subtype":"success","is_error":false,"result":"pong","session_id":"s1","stop_reason":"end_turn","total_cost_usd":0.01,"usage":{"input_tokens":2,"output_tokens":4,"cache_creation_input_tokens":10,"cache_read_input_tokens":0},"modelUsage":{"claude-sonnet-5-5":{}}}`

func TestClaudeCodeArgs(t *testing.T) {
	got := strings.Join(claudeCodeArgs(" opus ", " be brief "), "|")
	want := "-p|--output-format|json|--no-session-persistence|--tools||--model|opus|--system-prompt|be brief"
	if got != want {
		t.Fatalf("args = %q, want %q", got, want)
	}
	if got := strings.Join(claudeCodeArgs("", ""), "|"); strings.Contains(got, "--model") || strings.Contains(got, "--system-prompt") {
		t.Fatalf("empty model/system prompt must not add flags: %q", got)
	}
}

func TestClaudeCodeProviderNeedsNoAPIKey(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	var gotArgs []string
	var gotStdin string
	orig := runClaudeCode
	defer func() { runClaudeCode = orig }()
	runClaudeCode = func(_ context.Context, bin string, args, _ []string, stdin string) ([]byte, []byte, error) {
		gotArgs, gotStdin = append([]string{bin}, args...), stdin
		return []byte(claudeOKJSON), nil, nil
	}

	for _, name := range []string{"claude-code", "Claude_Code", "claudecode"} {
		r := (&promptTransitions{}).Prompt(name, "ping", "opus", "", "", "sys", 0.7, 99, nil)
		if r.Error != nil || !r.Success {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	resp := (&promptTransitions{}).ClaudeCode("ping", "", "", "", "", 0, 0, nil).Response.(map[string]interface{})
	if resp["text"] != "pong" || resp["provider"] != providerClaudeCode || resp["model"] != "claude-sonnet-5-5" || resp["id"] != "s1" {
		t.Fatalf("unexpected response: %#v", resp)
	}
	if usage := resp["usage"].(map[string]interface{}); usage["promptTokens"] != 12 || usage["totalTokens"] != 16 {
		t.Fatalf("unexpected usage: %#v", usage)
	}
	if gotStdin != "ping" || gotArgs[0] != "claude" {
		t.Fatalf("prompt must go to stdin of `claude`: bin=%q stdin=%q", gotArgs[0], gotStdin)
	}
}

func TestClaudeCodeErrors(t *testing.T) {
	orig := runClaudeCode
	defer func() { runClaudeCode = orig }()
	tr := &promptTransitions{}

	runClaudeCode = func(context.Context, string, []string, []string, string) ([]byte, []byte, error) {
		return []byte(`{"is_error":true,"result":"Not logged in"}`), nil, nil
	}
	if r := tr.ClaudeCode("hi", "", "", "", "", 0, 0, nil); r.Error == nil || !strings.Contains(r.Error.Error(), "Not logged in") {
		t.Fatalf("expected CLI error to surface, got %+v", r)
	}

	runClaudeCode = orig
	t.Setenv("CLAUDE_CODE_BIN", filepath.Join(t.TempDir(), "missing-claude"))
	r := tr.ClaudeCode("hi", "", "", "", "", 0, 0, nil)
	if r.Error == nil || r.StatusCode != 503 && r.StatusCode != 502 {
		t.Fatalf("missing binary should fail clearly, got %+v", r)
	}
	if r := tr.ClaudeCode("  ", "", "", "", "", 0, 0, nil); r.Error == nil {
		t.Fatal("empty prompt must be rejected")
	}
}

// Exercises the real process boundary with a fake `claude` that echoes stdin.
func TestClaudeCodeRunsRealProcess(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\ncat >/dev/null\nprintf '%s' '" + claudeOKJSON + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_BIN", bin)
	r := (&promptTransitions{}).ClaudeCode("hello", "", "", "", "", 0, 0, nil)
	if r.Error != nil || r.Response.(map[string]interface{})["text"] != "pong" {
		t.Fatalf("%+v", r)
	}
}

func TestResolveClaudeCode(t *testing.T) {
	t.Setenv("AI_MODEL", "")
	t.Setenv("CLAUDE_CODE_MODEL", "")
	t.Setenv("CLAUDE_CODE_BASE_URL", "")
	t.Setenv("LOCAL_AI_BASE_URL", "")
	t.Setenv("LMSTUDIO_BASE_URL", "")
	r := (&promptTransitions{}).Resolve("claude-cli", "", "")
	if m := r.Response.(map[string]interface{}); r.Error != nil || m["provider"] != providerClaudeCode || m["baseURL"] != "" {
		t.Fatalf("%+v", r)
	}
	r = (&promptTransitions{}).Resolve("LMStudio", "qwen/x", "")
	if m := r.Response.(map[string]interface{}); r.Error != nil || m["provider"] != providerClaudeLocal || m["baseURL"] != defaultLocalBaseURL || m["model"] != "qwen/x" {
		t.Fatalf("%+v", r)
	}
}

func fakeLMStudio(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen/qwen3-1.7b"},{"id":"openai/gpt-oss-20b"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLocalModelsListsServerModels(t *testing.T) {
	srv := fakeLMStudio(t)
	for _, base := range []string{srv.URL, srv.URL + "/v1/"} {
		r := (&promptTransitions{}).LocalModels(base)
		models, _ := r.Response.(map[string]interface{})["models"].([]string)
		if r.Error != nil || len(models) != 2 || models[0] != "qwen/qwen3-1.7b" {
			t.Fatalf("%s: %+v", base, r)
		}
	}
	if r := (&promptTransitions{}).LocalModels("http://127.0.0.1:1"); r.Error == nil {
		t.Fatal("unreachable server must fail")
	}
}

func TestClaudeCodeLocalPointsCLIAtLocalServer(t *testing.T) {
	srv := fakeLMStudio(t)
	var gotEnv, gotArgs []string
	orig := runClaudeCode
	defer func() { runClaudeCode = orig }()
	runClaudeCode = func(_ context.Context, _ string, args, env []string, _ string) ([]byte, []byte, error) {
		gotArgs, gotEnv = args, env
		return []byte(claudeOKJSON), nil, nil
	}

	r := (&promptTransitions{}).Prompt("lmstudio", "ping", "qwen/qwen3-1.7b", "", srv.URL, "", 0, 0, nil)
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	resp := r.Response.(map[string]interface{})
	if resp["provider"] != providerClaudeLocal {
		t.Fatalf("provider = %v", resp["provider"])
	}
	if _, ok := resp["costUSD"]; ok {
		t.Fatal("cost is meaningless for local models and must be omitted")
	}
	env := strings.Join(gotEnv, "\n")
	for _, want := range []string{"ANTHROPIC_BASE_URL=" + srv.URL, "ANTHROPIC_AUTH_TOKEN=lmstudio", "ANTHROPIC_API_KEY=\n", "ANTHROPIC_DEFAULT_HAIKU_MODEL=qwen/qwen3-1.7b"} {
		if !strings.Contains(env+"\n", want) {
			t.Fatalf("env missing %q:\n%s", want, env)
		}
	}
	if !strings.Contains(strings.Join(gotArgs, "|"), "--model|qwen/qwen3-1.7b") {
		t.Fatalf("args = %v", gotArgs)
	}
}

func TestClaudeCodeLocalWithoutModelListsAvailable(t *testing.T) {
	srv := fakeLMStudio(t)
	t.Setenv("LOCAL_AI_MODEL", "")
	t.Setenv("LMSTUDIO_MODEL", "")
	t.Setenv("AI_MODEL", "")
	r := (&promptTransitions{}).ClaudeCodeLocal("ping", "", "", srv.URL, "", 0, 0, nil)
	if r.Error == nil || !strings.Contains(r.Error.Error(), "openai/gpt-oss-20b") || r.StatusCode != 400 {
		t.Fatalf("expected the model list in the error, got %+v", r)
	}
}

func TestClaudeCodeEnvForAnthropicIsOptional(t *testing.T) {
	if env := claudeCodeEnv(providerConfig{Name: providerClaudeCode}); len(env) != 0 {
		t.Fatalf("login-based claude-code must not override the environment: %v", env)
	}
	env := strings.Join(claudeCodeEnv(providerConfig{Name: providerClaudeCode, APIKey: "k", BaseURL: "http://gw"}), " ")
	if !strings.Contains(env, "ANTHROPIC_API_KEY=k") || !strings.Contains(env, "ANTHROPIC_BASE_URL=http://gw") {
		t.Fatalf("env = %s", env)
	}
}

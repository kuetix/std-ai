package transitions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/kuetix/engine/engine/domain"
)

const (
	// providerClaudeCode runs `claude -p` against Anthropic with the local
	// Claude Code login (or an explicit key / endpoint).
	providerClaudeCode = "claude-code"
	// providerClaudeLocal runs `claude -p` against a local Anthropic-compatible
	// server such as LM Studio, so Claude Code drives a local model.
	providerClaudeLocal = "claude-code-local"

	defaultLocalBaseURL = "http://localhost:1234"

	// claudeCodeTimeout bounds one `claude -p` call.
	claudeCodeTimeout = 5 * time.Minute
)

type claudeCodeResponse struct {
	Type       string  `json:"type"`
	Subtype    string  `json:"subtype"`
	IsError    bool    `json:"is_error"`
	Result     string  `json:"result"`
	SessionID  string  `json:"session_id"`
	StopReason string  `json:"stop_reason"`
	CostUSD    float64 `json:"total_cost_usd"`
	Usage      struct {
		InputTokens         int `json:"input_tokens"`
		OutputTokens        int `json:"output_tokens"`
		CacheCreationTokens int `json:"cache_creation_input_tokens"`
		CacheReadTokens     int `json:"cache_read_input_tokens"`
	} `json:"usage"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
}

// runClaudeCode executes the Claude Code CLI. It is a variable so tests can
// replace the process boundary.
var runClaudeCode = func(ctx context.Context, bin string, args, env []string, stdin string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	// Run from a neutral directory so the call is a plain model query and does
	// not pick up the CLAUDE.md / settings of whatever project the engine runs in.
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), env...) // later entries win over inherited ones
	cmd.Stdin = strings.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return out.Bytes(), errBuf.Bytes(), err
}

func claudeCodeArgs(model, systemPrompt string) []string {
	// The prompt is passed on stdin, which avoids argument-length limits and
	// prompts that start with "-". Tools are disabled: this is a text completion,
	// not an agent session that may edit files or run commands.
	args := []string{"-p", "--output-format", "json", "--no-session-persistence", "--tools", ""}
	if model = strings.TrimSpace(model); model != "" {
		args = append(args, "--model", model)
	}
	if systemPrompt = strings.TrimSpace(systemPrompt); systemPrompt != "" {
		args = append(args, "--system-prompt", systemPrompt)
	}
	return args
}

// claudeCodeEnv returns the environment overrides that point the claude process
// at the configured endpoint.
func claudeCodeEnv(cfg providerConfig) []string {
	var env []string
	if cfg.Name == providerClaudeLocal {
		env = append(env,
			"ANTHROPIC_BASE_URL="+cfg.BaseURL,
			"ANTHROPIC_AUTH_TOKEN="+cfg.APIKey,
			"ANTHROPIC_API_KEY=", // an API key would take precedence over the token
		)
		// Claude Code also issues background requests with its small/fast model;
		// route every model slot to the one local model.
		for _, name := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL"} {
			env = append(env, name+"="+cfg.Model)
		}
		return env
	}
	if cfg.BaseURL != "" {
		env = append(env, "ANTHROPIC_BASE_URL="+cfg.BaseURL)
	}
	if cfg.APIKey != "" {
		env = append(env, "ANTHROPIC_API_KEY="+cfg.APIKey)
	}
	return env
}

// localModelsURL builds the OpenAI-style model list endpoint of a local server.
func localModelsURL(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	clean = strings.TrimSuffix(clean, "/v1")
	return clean + "/v1/models"
}

// listLocalModels asks a local server (LM Studio) which models it offers.
func listLocalModels(baseURL string) ([]string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(localModelsURL(baseURL))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("model list returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(payload.Data))
	for _, m := range payload.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	return models, nil
}

// executeClaudeCodeRequest answers a prompt through the local `claude -p` CLI.
// For claude-code it uses the user's Claude Code login (or the given key and
// endpoint); for claude-code-local it points the CLI at a local server such as
// LM Studio. temperature and maxTokens are not supported by the CLI and are
// ignored.
func executeClaudeCodeRequest(cfg providerConfig, prompt, systemPrompt string) (domain.FlowStepResult, int, error) {
	bin := firstNonEmpty(resolveFirstEnv("CLAUDE_CODE_BIN"), "claude")
	local := cfg.Name == providerClaudeLocal

	if local && cfg.Model == "" {
		models, err := listLocalModels(cfg.BaseURL)
		if err != nil {
			return domain.FlowStepResult{}, http.StatusServiceUnavailable, fmt.Errorf("claude-code-local: model is required and the server at %s did not list models: %w", cfg.BaseURL, err)
		}
		return domain.FlowStepResult{}, http.StatusBadRequest, fmt.Errorf("claude-code-local: model is required; available at %s: %s", cfg.BaseURL, strings.Join(models, ", "))
	}

	ctx, cancel := context.WithTimeout(context.Background(), claudeCodeTimeout)
	defer cancel()

	stdout, stderr, err := runClaudeCode(ctx, bin, claudeCodeArgs(cfg.Model, systemPrompt), claudeCodeEnv(cfg), prompt)
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return domain.FlowStepResult{}, http.StatusGatewayTimeout, fmt.Errorf("claude-code timed out after %s", claudeCodeTimeout)
		case errors.Is(err, exec.ErrNotFound):
			return domain.FlowStepResult{}, http.StatusServiceUnavailable, fmt.Errorf("claude-code: %q not found; install Claude Code or set CLAUDE_CODE_BIN", bin)
		}
		detail := strings.TrimSpace(string(stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(stdout))
		}
		return domain.FlowStepResult{}, http.StatusBadGateway, fmt.Errorf("claude-code failed: %v: %s", err, truncate(detail, 500))
	}

	var payload claudeCodeResponse
	if err := json.Unmarshal(stdout, &payload); err != nil {
		return domain.FlowStepResult{}, http.StatusBadGateway, fmt.Errorf("failed to decode claude-code output: %w", err)
	}
	if payload.IsError {
		return domain.FlowStepResult{}, http.StatusBadGateway, fmt.Errorf("claude-code returned an error: %s", truncate(payload.Result, 500))
	}
	if strings.TrimSpace(payload.Result) == "" {
		return domain.FlowStepResult{}, http.StatusBadGateway, fmt.Errorf("claude-code response did not contain any text")
	}

	model := cfg.Model
	if len(payload.ModelUsage) > 0 {
		names := make([]string, 0, len(payload.ModelUsage))
		for name := range payload.ModelUsage {
			names = append(names, name)
		}
		sort.Strings(names)
		model = names[0]
	}
	promptTokens := payload.Usage.InputTokens + payload.Usage.CacheCreationTokens + payload.Usage.CacheReadTokens

	response := map[string]interface{}{
		"provider":     cfg.Name,
		"id":           payload.SessionID,
		"model":        model,
		"text":         strings.TrimSpace(payload.Result),
		"role":         "assistant",
		"finishReason": payload.StopReason,
		"usage": map[string]interface{}{
			"promptTokens":     promptTokens,
			"completionTokens": payload.Usage.OutputTokens,
			"totalTokens":      promptTokens + payload.Usage.OutputTokens,
		},
	}
	if !local {
		// The CLI prices unknown local models as if they were paid ones.
		response["costUSD"] = payload.CostUSD
	}
	return domain.FlowStepResult{Success: true, StatusCode: http.StatusOK, Response: response}, http.StatusOK, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ClaudeCode sends a prompt to Anthropic through the Claude Code CLI
// (`claude -p`) using the local Claude Code login. apiKey and baseURL are
// optional overrides (ANTHROPIC_API_KEY / ANTHROPIC_BASE_URL for the process);
// temperature, maxTokens and headers are not used.
func (t *promptTransitions) ClaudeCode(prompt, model, apiKey, baseURL, systemPrompt string, temperature float64, maxTokens int, headers map[string]interface{}) (r domain.FlowStepResult) {
	return callProvider(providerClaudeCode, prompt, model, apiKey, baseURL, systemPrompt, temperature, maxTokens, headers)
}

// ClaudeCodeLocal runs `claude -p` against a local Anthropic-compatible server
// such as LM Studio (default http://localhost:1234), so Claude Code drives a
// local model. model is required (see LocalModels); apiKey defaults to a
// placeholder token.
func (t *promptTransitions) ClaudeCodeLocal(prompt, model, apiKey, baseURL, systemPrompt string, temperature float64, maxTokens int, headers map[string]interface{}) (r domain.FlowStepResult) {
	return callProvider(providerClaudeLocal, prompt, model, apiKey, baseURL, systemPrompt, temperature, maxTokens, headers)
}

// LocalModels lists the models offered by a local server (LM Studio), for
// choosing the model argument of ClaudeCodeLocal.
func (t *promptTransitions) LocalModels(baseURL string) (r domain.FlowStepResult) {
	baseURL = firstNonEmpty(baseURL, resolveFirstEnv("LOCAL_AI_BASE_URL", "LMSTUDIO_BASE_URL"), defaultLocalBaseURL)
	models, err := listLocalModels(baseURL)
	if err != nil {
		r.Error = fmt.Errorf("failed to list models at %s: %w", baseURL, err)
		r.StatusCode = http.StatusServiceUnavailable
		return
	}
	r.Success = true
	r.StatusCode = http.StatusOK
	r.Response = map[string]interface{}{"baseURL": baseURL, "models": models}
	return
}

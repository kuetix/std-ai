package transitions

import "testing"

func TestResolveOpenAIEndpoint(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		baseURL string
		want    string
	}{
		{
			name:    "default endpoint",
			baseURL: "",
			want:    "https://api.openai.com/v1/chat/completions",
		},
		{
			name:    "base url without version",
			baseURL: "https://example.com",
			want:    "https://example.com/v1/chat/completions",
		},
		{
			name:    "base url with version",
			baseURL: "https://example.com/v1",
			want:    "https://example.com/v1/chat/completions",
		},
		{
			name:    "full endpoint",
			baseURL: "https://example.com/v1/chat/completions",
			want:    "https://example.com/v1/chat/completions",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := resolveOpenAIEndpoint(tc.baseURL)
			if got != tc.want {
				t.Fatalf("resolveOpenAIEndpoint(%q) = %q, want %q", tc.baseURL, got, tc.want)
			}
		})
	}
}

func TestResolveAnthropicEndpoint(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		baseURL string
		want    string
	}{
		{name: "default endpoint", baseURL: "", want: "https://api.anthropic.com/v1/messages"},
		{name: "base url without version", baseURL: "https://example.com", want: "https://example.com/v1/messages"},
		{name: "base url with version", baseURL: "https://example.com/v1", want: "https://example.com/v1/messages"},
		{name: "full endpoint", baseURL: "https://example.com/v1/messages", want: "https://example.com/v1/messages"},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := resolveAnthropicEndpoint(tc.baseURL)
			if got != tc.want {
				t.Fatalf("resolveAnthropicEndpoint(%q) = %q, want %q", tc.baseURL, got, tc.want)
			}
		})
	}
}

func TestResolveGeminiEndpoint(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		baseURL string
		model   string
		want    string
	}{
		{name: "default endpoint", baseURL: "", model: "gemini-2.0-flash", want: "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent"},
		{name: "custom base url", baseURL: "https://example.com/v1beta", model: "gemini-2.0-flash", want: "https://example.com/v1beta/models/gemini-2.0-flash:generateContent"},
		{name: "model path provided", baseURL: "https://example.com/v1beta/models/gemini-2.0-flash", model: "gemini-2.0-flash", want: "https://example.com/v1beta/models/gemini-2.0-flash:generateContent"},
		{name: "full endpoint", baseURL: "https://example.com/v1beta/models/gemini-2.0-flash:generateContent", model: "gemini-2.0-flash", want: "https://example.com/v1beta/models/gemini-2.0-flash:generateContent"},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := resolveGeminiEndpoint(tc.baseURL, tc.model)
			if got != tc.want {
				t.Fatalf("resolveGeminiEndpoint(%q, %q) = %q, want %q", tc.baseURL, tc.model, got, tc.want)
			}
		})
	}
}

func TestResolveProviderConfig(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	t.Run("openai default", func(t *testing.T) {
		t.Setenv("OPENAI_API_KEY", "openai-key")
		cfg := resolveProviderConfig("", "", "", "")
		if cfg.Name != providerOpenAI || cfg.APIKey != "openai-key" || cfg.Model != "gpt-4.1-mini" {
			t.Fatalf("unexpected openai config: %#v", cfg)
		}
	})

	t.Run("anthropic env", func(t *testing.T) {
		t.Setenv("ANTHROPIC_API_KEY", "anthropic-key")
		cfg := resolveProviderConfig("anthropic", "", "", "")
		if cfg.Name != providerAnthropic || cfg.APIKey != "anthropic-key" || cfg.Model != "claude-3-5-sonnet-latest" {
			t.Fatalf("unexpected anthropic config: %#v", cfg)
		}
	})

	t.Run("gemini env", func(t *testing.T) {
		t.Setenv("GEMINI_API_KEY", "gemini-key")
		cfg := resolveProviderConfig("gemini", "", "", "")
		if cfg.Name != providerGemini || cfg.APIKey != "gemini-key" || cfg.Model != "gemini-2.0-flash" {
			t.Fatalf("unexpected gemini config: %#v", cfg)
		}
	})
}

func TestResolveTransition(t *testing.T) {
	t.Setenv("AI_MODEL", "")
	t.Setenv("OPENAI_MODEL", "")
	t.Setenv("ANTHROPIC_MODEL", "")
	t.Setenv("GEMINI_MODEL", "")

	prompt := &promptTransitions{}

	result := prompt.Resolve("anthropic", "", "")
	if !result.Success {
		t.Fatalf("Resolve failed: %v", result.Error)
	}
	payload := result.Response.(map[string]interface{})
	if payload["provider"] != providerAnthropic || payload["model"] != "claude-3-5-sonnet-latest" {
		t.Fatalf("unexpected resolve payload: %#v", payload)
	}
	// Resolve must not leak the API key.
	if _, leaked := payload["apiKey"]; leaked {
		t.Fatalf("Resolve leaked apiKey: %#v", payload)
	}

	if bad := prompt.Resolve("madeup", "", ""); bad.Success || bad.StatusCode != 400 {
		t.Fatalf("expected unsupported provider to fail with 400, got success=%v code=%d", bad.Success, bad.StatusCode)
	}
}

func TestPromptValidation(t *testing.T) {
	t.Parallel()

	prompt := &promptTransitions{}
	if r := prompt.OpenAI("   ", "", "k", "", "", 0, 0, nil); r.Success || r.StatusCode != 400 {
		t.Fatalf("expected empty prompt to fail with 400, got success=%v code=%d", r.Success, r.StatusCode)
	}
	if r := prompt.OpenAI("hi", "", "k", "", "", -1, 0, nil); r.Success || r.StatusCode != 400 {
		t.Fatalf("expected negative temperature to fail with 400, got code=%d", r.StatusCode)
	}
	if r := prompt.Prompt("madeup", "hi", "", "k", "", "", 0, 0, nil); r.Success || r.StatusCode != 400 {
		t.Fatalf("expected unsupported provider to fail with 400, got code=%d", r.StatusCode)
	}
}

func TestPromptRequiresAPIKey(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	prompt := &promptTransitions{}
	if r := prompt.OpenAI("hi", "", "", "", "", 0, 0, nil); r.Success || r.StatusCode != 401 {
		t.Fatalf("expected missing apiKey to fail with 401, got success=%v code=%d", r.Success, r.StatusCode)
	}
}

func TestBuildPromptMessages(t *testing.T) {
	t.Parallel()

	withSystem := buildPromptMessages("You are helpful", "hello")
	if len(withSystem) != 2 {
		t.Fatalf("expected 2 messages with system prompt, got %d", len(withSystem))
	}
	if withSystem[0].Role != "system" || withSystem[0].Content != "You are helpful" {
		t.Fatalf("unexpected system message: %#v", withSystem[0])
	}
	if withSystem[1].Role != "user" || withSystem[1].Content != "hello" {
		t.Fatalf("unexpected user message: %#v", withSystem[1])
	}

	withoutSystem := buildPromptMessages("", "hello")
	if len(withoutSystem) != 1 {
		t.Fatalf("expected 1 message without system prompt, got %d", len(withoutSystem))
	}
	if withoutSystem[0].Role != "user" || withoutSystem[0].Content != "hello" {
		t.Fatalf("unexpected user-only message: %#v", withoutSystem[0])
	}
}

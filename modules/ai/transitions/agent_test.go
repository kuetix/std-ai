package transitions

import (
	"strings"
	"testing"
)

func TestParseAgentDecision(t *testing.T) {
	t.Parallel()

	decision, err := parseAgentDecision(`{"action":"tool","tool":{"name":"lookup","input":{"id":"42"}}}`)
	if err != nil {
		t.Fatalf("parseAgentDecision returned error: %v", err)
	}
	if decision.Action != agentActionTool {
		t.Fatalf("unexpected action: %s", decision.Action)
	}
	if decision.Tool == nil || decision.Tool.Name != "lookup" {
		t.Fatalf("unexpected tool: %#v", decision.Tool)
	}
	if got := decision.Tool.Input["id"]; got != "42" {
		t.Fatalf("unexpected tool input: %#v", decision.Tool.Input)
	}
}

func TestExtractJSONObject(t *testing.T) {
	t.Parallel()

	raw := "```json\n{\"action\":\"final\",\"final\":\"done\"}\n```"
	got := extractJSONObject(raw)
	want := "{\"action\":\"final\",\"final\":\"done\"}"
	if got != want {
		t.Fatalf("extractJSONObject() = %q, want %q", got, want)
	}
}

func TestParseTools(t *testing.T) {
	t.Parallel()

	tools, err := parseTools(map[string]interface{}{
		"lookup-user": map[string]interface{}{
			"kind":        "workflow",
			"target":      "users/find",
			"description": "Find a user",
			"input": map[string]interface{}{
				"source": "agent",
			},
		},
	})
	if err != nil {
		t.Fatalf("parseTools returned error: %v", err)
	}

	spec := tools["lookup-user"]
	if spec.Target != "users/find" {
		t.Fatalf("unexpected target: %#v", spec)
	}
	if spec.Input["source"] != "agent" {
		t.Fatalf("unexpected input: %#v", spec.Input)
	}
}

func TestAgentBuildPrompt(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	result := agent.BuildPrompt("look up a user", "be terse", map[string]interface{}{
		"lookup": map[string]interface{}{"kind": "workflow", "target": "users/find"},
	}, nil)
	if !result.Success {
		t.Fatalf("BuildPrompt failed: %v", result.Error)
	}
	payload := result.Response.(map[string]interface{})
	prompt, _ := payload["prompt"].(string)
	if !strings.Contains(prompt, "look up a user") {
		t.Fatalf("prompt missing goal: %q", prompt)
	}
	if !strings.Contains(prompt, "lookup") {
		t.Fatalf("prompt missing tool name: %q", prompt)
	}
	if sys, _ := payload["systemPrompt"].(string); !strings.Contains(sys, "be terse") {
		t.Fatalf("system prompt missing caller text: %q", sys)
	}
	allowed, _ := payload["allowedTools"].([]string)
	if len(allowed) != 1 || allowed[0] != "lookup" {
		t.Fatalf("unexpected allowed tools: %#v", allowed)
	}
}

func TestAgentBuildPromptRequiresGoal(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	if result := agent.BuildPrompt("  ", "", nil, nil); result.Success {
		t.Fatalf("expected failure for empty goal")
	}
}

func TestAgentParseDecisionFinal(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	result := agent.ParseDecision(`{"action":"final","final":"done"}`, map[string]interface{}{})
	if !result.Success {
		t.Fatalf("ParseDecision failed: %v", result.Error)
	}
	payload := result.Response.(map[string]interface{})
	if payload["action"] != agentActionFinal || payload["final"] != "done" {
		t.Fatalf("unexpected decision payload: %#v", payload)
	}
}

func TestAgentParseDecisionRejectsNonAllowlisted(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	result := agent.ParseDecision(`{"action":"tool","tool":{"name":"danger","input":{}}}`, map[string]interface{}{
		"safe": map[string]interface{}{"kind": "workflow", "target": "x/y"},
	})
	if result.Success {
		t.Fatalf("expected non-allowlisted tool to be rejected")
	}
	if result.StatusCode != 403 {
		t.Fatalf("expected 403, got %d", result.StatusCode)
	}
}

func TestAgentAppendTurnAccumulates(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	first := agent.AppendTurn(nil, 1, "assistant", map[string]interface{}{"raw": "a"})
	if !first.Success {
		t.Fatalf("AppendTurn failed: %v", first.Error)
	}
	firstPayload := first.Response.(map[string]interface{})
	turns := firstPayload["turns"].([]interface{})
	if firstPayload["count"] != 1 || len(turns) != 1 {
		t.Fatalf("unexpected first count: %#v", firstPayload)
	}

	second := agent.AppendTurn(turns, 1, "tool", map[string]interface{}{"name": "lookup"})
	secondPayload := second.Response.(map[string]interface{})
	if secondPayload["count"] != 2 {
		t.Fatalf("expected count 2, got %#v", secondPayload["count"])
	}
	if len(secondPayload["turns"].([]interface{})) != 2 {
		t.Fatalf("turns did not accumulate: %#v", secondPayload["turns"])
	}
	// Original slice must not be mutated.
	if len(turns) != 1 {
		t.Fatalf("AppendTurn mutated input slice: %#v", turns)
	}
}

func TestAgentExecuteToolRejectsNonAllowlisted(t *testing.T) {
	t.Parallel()

	agent := &agentTransitions{}
	if result := agent.ExecuteExternalTool("missing", map[string]interface{}{}, nil); result.Success || result.StatusCode != 403 {
		t.Fatalf("expected 403 for missing tool, got success=%v code=%d", result.Success, result.StatusCode)
	}
}

func TestParseToolsWithMCP(t *testing.T) {
	t.Parallel()

	tools, err := parseTools(map[string]interface{}{
		"search-docs": map[string]interface{}{
			"kind":      "mcp",
			"target":    "http://localhost:8080/mcp",
			"tool":      "docs_search",
			"transport": "http",
		},
	})
	if err != nil {
		t.Fatalf("parseTools returned error: %v", err)
	}

	spec := tools["search-docs"]
	if spec.Kind != agentToolMCP {
		t.Fatalf("unexpected kind: %#v", spec)
	}
	if spec.Options["tool"] != "docs_search" {
		t.Fatalf("unexpected options: %#v", spec.Options)
	}
}

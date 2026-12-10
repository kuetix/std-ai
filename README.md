# ai

`std-ai` provides AI-oriented transitions and workflows for Kuetix packages.

## Included transitions

Prompt (`ai/prompt`):

- `ai/prompt.OpenAI` — sends a prompt to an OpenAI-compatible endpoint
- `ai/prompt.Anthropic` — sends a prompt to the Anthropic messages endpoint
- `ai/prompt.Gemini` — sends a prompt to the Gemini generateContent endpoint
- `ai/prompt.ClaudeCode` — sends a prompt to Anthropic through the Claude Code CLI (`claude -p`); no API key, uses your Claude Code login
- `ai/prompt.ClaudeCodeLocal` — runs `claude -p` against a local Anthropic-compatible server (LM Studio), so Claude Code drives a local model
- `ai/prompt.LocalModels` — lists the models a local server offers, for the `model` argument of `ClaudeCodeLocal`
- `ai/prompt.Resolve` — normalizes the provider and resolves its model/base URL (no API key, no model call)
- `ai/prompt.Prompt` — thin router over the provider transitions

Agent (`ai/agent`):

- `ai/agent.BuildPrompt` — parses the tool registry and assembles one turn's prompt
- `ai/agent.ParseDecision` — parses a raw model reply into a validated, allowlisted decision
- `ai/agent.Decide` — composes `BuildPrompt → prompt.Prompt → ParseDecision`
- `ai/agent.ExecuteWorkflowTool` — runs a workflow/feature/solution tool
- `ai/agent.ExecuteExternalTool` — runs an http/mcp/external tool
- `ai/agent.ExecuteTool` — routes a tool call to the workflow or external executor
- `ai/agent.AppendTurn` — appends a turn to the running transcript (accumulator)
- `ai/agent.Run` — runs the full think/act loop

External (`ai/external`):

- `ai/external.HTTP` — adapter for arbitrary HTTP tools
- `ai/external.MCP` — adapter for MCP tools over HTTP, SSE, or stdio
- `ai/external.Execute` — generic external adapter dispatcher

The larger transitions are decomposed into smaller, independently callable ones:
`Prompt` is a router over `OpenAI`/`Anthropic`/`Gemini`/`ClaudeCode`/`ClaudeCodeLocal`; `Decide` composes
`BuildPrompt`/`ParseDecision`; `ExecuteTool` routes to
`ExecuteWorkflowTool`/`ExecuteExternalTool`; and `Run` drives the loop over
`Decide`/`ExecuteTool`/`AppendTurn`.

## Engine constraints (why the loop and routing live in Go)

The decomposition stops at the transition layer on purpose. With this engine
build (`engine@v1.0.0`), the workflow layer cannot express the branching or
looping needed to split these flows further into WSL states:

- **`when` / `if` conditions are not evaluated at runtime.** The condition is
  only token-substituted, then compared against the literal string `"false"`, so
  a comparison such as `$x.provider == "gemini"` never reduces to `"false"` and
  the first/true branch is always taken. Multi-way provider routing therefore
  has to stay inside `ai/prompt.Prompt`.
- **State revisits do not re-evaluate accumulating data.** A cyclic graph with a
  guard (e.g. `on success when $turns.count < n -> Step`) loops forever, so the
  agent's think/act loop has to stay inside `ai/agent.Run`. Linear chains of
  distinct states do accumulate correctly.
- **`$args.x ?? {}` / `?? []` defaults render as strings.** An empty object/array
  used as a `??` default is passed to the transition as the string `"{ }"`,
  which fails map/array conversion. The bundled workflows now pass a literal
  `{}` for the optional `headers` argument instead; pass a non-empty `tools`
  map (or rely on a constant default, as `copilot_like_agent.wsl` does).

## Environment variables

- Common overrides:
  - `AI_API_KEY`
  - `AI_MODEL`
  - `AI_BASE_URL`
- OpenAI:
  - `OPENAI_API_KEY`
  - `OPENAI_MODEL`
  - `OPENAI_BASE_URL`
- Anthropic:
  - `ANTHROPIC_API_KEY`
  - `ANTHROPIC_MODEL`
  - `ANTHROPIC_BASE_URL`
- Gemini:
  - `GEMINI_API_KEY` or `GOOGLE_API_KEY`
  - `GEMINI_MODEL`
  - `GEMINI_BASE_URL`
- Claude Code (`provider="claude-code"`, aliases `claude_code`, `claudecode`, `claude-cli`) — Anthropic via the `claude` login:
  - no API key needed; `apiKey` / `baseURL` optionally set `ANTHROPIC_API_KEY` / `ANTHROPIC_BASE_URL` for the process
  - `CLAUDE_CODE_MODEL` (or `AI_MODEL`) — optional, empty uses the CLI default
  - `CLAUDE_CODE_BASE_URL` — optional endpoint override
  - `CLAUDE_CODE_BIN` — path to the binary, default `claude`
- Claude Code on a local model (`provider="claude-code-local"`, aliases `lmstudio`, `claude-local`, `claude_code_local`):
  - `baseURL` / `LOCAL_AI_BASE_URL` / `LMSTUDIO_BASE_URL` — default `http://localhost:1234`
  - `model` / `LOCAL_AI_MODEL` / `LMSTUDIO_MODEL` — required; when missing, the error lists the models the server offers (or call `ai/prompt.LocalModels`)
  - `apiKey` / `LOCAL_AI_API_KEY` / `LMSTUDIO_API_KEY` — placeholder token, default `lmstudio`
  - every Claude Code model slot is routed to the chosen local model; `costUSD` is omitted because the CLI prices unknown models as paid ones
- Both Claude Code providers send the prompt on stdin to `claude -p --output-format json --tools ""` from a neutral
  working directory, so it is a plain text completion with no file or shell access. `temperature` and `maxTokens`
  are ignored by the CLI.

## Workflow example

```bash
kue run workflows/ai/prompt.wsl provider="openai" prompt="Write a haiku about workflows"
kue run workflows/ai/prompt.wsl provider="anthropic" prompt="Write a haiku about workflows"
kue run workflows/ai/prompt.wsl provider="gemini" prompt="Write a haiku about workflows"
kue run workflows/ai/prompt.wsl provider="claude-code" prompt="Write a haiku about workflows"
kue run workflows/ai/prompt.wsl provider="lmstudio" model="qwen/qwen3-1.7b" prompt="Write a haiku about workflows"
```

## Agent workflow example

The agent expects a `tools` object where each tool points to a workflow, feature, or solution:

```wsl
action ai/agent.Run(
  goal: "Look up a user and summarize the result",
  provider: "anthropic",
  tools: {
    lookupUser: {
      kind: "workflow",
      target: "users/find",
      description: "Find a user by email"
    },
    docsSearch: {
      kind: "mcp",
      target: "http://127.0.0.1:8080/mcp",
      tool: "docs_search",
      transport: "http",
      description: "Search the docs MCP server"
    },
    crmRequest: {
      kind: "http",
      target: "https://crm.example.com/search",
      method: "POST",
      headers: {
        Authorization: "Bearer token"
      },
      description: "Call CRM search API"
    }
  }
) as AgentResult
```

The registry itself is the allowlist: the agent can only call tools declared in `tools`.

## Can WSL run a custom Copilot-like agent?

Yes. In this architecture:

- **WSL** provides the orchestration boundary and stable entrypoint.
- **`ai/agent.Run`** provides the think/act loop.
- **the tool registry** defines what the agent is allowed to do.
- **MCP / HTTP / workflow tools** provide the actual capabilities.

That means you can build your own coding agent, but it will only feel “Copilot-like” if you expose coding tools such as:

- file tree
- grep / code search
- file read
- patch / write
- test / validate
- build
- git diff
- changed files
- issue / pull request lookup
- docs lookup

An example workflow is included at `workflows/ai/copilot_like_agent.wsl`.

Example:

```bash
kue run workflows/ai/copilot_like_agent.wsl \
  goal="Find where invoice totals are calculated, fix rounding, and explain the change" \
  provider="openai" \
  baseURL="http://localhost:11434/v1" \
  model="llama3.1"
```

The bundled example now includes these allowlisted tools:

- `fileTree`
- `grepWorkspace`
- `readFile`
- `applyPatch`
- `runTests`
- `buildProject`
- `gitDiff`
- `changedFiles`
- `lookupIssue`
- `lookupPullRequest`
- `lookupDocs`

The bundled example uses illustrative MCP/HTTP endpoints and tool names:

- `http://127.0.0.1:8080/mcp`
- `http://127.0.0.1:8090/run-tests`
- `http://127.0.0.1:8090/build`
- `http://127.0.0.1:8090/github/issue`
- `http://127.0.0.1:8090/github/pull-request`
- `http://127.0.0.1:8090/docs/search`

Replace those with your real MCP server, HTTP tool runner, or pass your own `tools` map at runtime.

Important: `packages/ai` now supports these tools at the registry level, but the example endpoints and MCP tool names are still integration points you must provide. The current `engine/cmd/mcp-server` only exposes WSL/transition tooling, so Copilot-like repository tools must come from your own MCP server or HTTP services.

The model must answer with strict JSON:

```json
{"action":"tool","tool":{"name":"lookupUser","input":{"email":"a@b.com"}}}
```

or

```json
{"action":"final","final":"Done. Here is the summary..."}
```

## Development

```bash
make build
make test
```

---
type: Concept
title: "Change Log"
description: "All updates and modifications to this knowledge bundle are tracked chronologically below."
tags:
  - please
  - go
  - log
timestamp: "2026-07-09T14:38:00-07:00"
---

# Change Log

All updates and modifications to this knowledge bundle are tracked chronologically below.

## 2026-07-05

* **Initialized OKF Bundle**: Created the project-level [index.md](index.md) and [log.md](log.md).
* **Structured Decisions Index**: Created the [decisions/index.md](decisions/index.md) sub-index and initialized ADRs [001-tui-framework.md](decisions/001-tui-framework.md) (Bubble Tea/Lipgloss), [002-graph-sqlite-storage.md](decisions/002-graph-sqlite-storage.md) (SQLite WAL mode), and [003-embedded-visualizer.md](decisions/003-embedded-visualizer.md) (Embedded D3 server).
* **Documented Core Concepts**: Added [context_resonance.md](docs/context_resonance.md) describing the exponential decay pruning algorithm, and [natural_pacing.md](docs/natural_pacing.md) detailing the punctuation-sensitive stream streaming loop.
* **Documented Engine Package Structure**: Created the sub-index at [internal/engine/index.md](internal/engine/index.md) describing the core Go packages for the DAG graph model, database persistence, LLM client drivers, and JIT tools.
* **Documented TUI Package Structure**: Created the sub-index at [internal/tui/index.md](internal/tui/index.md) mapping Bubble Tea model states, TUI event handlers, visual view modules, keymaps, and streaming components.

## 2026-07-06

* **Refactored Automated Context Supplement**: Adjusted `generateSystemSupplement()` in [internal/tui/handlers.go](internal/tui/handlers.go) to read from `index.md` instead of `README.md` for folder-level index knowledge.

## 2026-07-08

* **Fixed CLI and TUI Harness Bugs**:
    * Resolved validation crash on CLI piped stdin by auto-generating tool IDs for `RoleTool` node creation in [service.go](internal/engine/service.go).
    * Enabled combining piped stdin context and positional arguments sequentially in [main.go](cmd/please/main.go).
    * Fixed TUI `ctrl+c` exit failure in `/map` mode by hoisting the exit check to the top of `handleKeyEvent` in [keys.go](internal/tui/keys.go).
    * Stopped hidden text input keystroke capture when viewport overrides are active in [keys.go](internal/tui/keys.go).

## 2026-07-09

* **Approved ssh Tool**: Added `ssh` to the `allowedCommands` list in [tool_defaults.go](internal/engine/tool_defaults.go) to allow the harness engine to use SSH commands.
* **Streamlined Agent Bootstrap Memory**: Refactored [GEMINI.md](GEMINI.md) into a thin orientation anchor, deleting redundant features, configurations, and resolved debates, and pointing agents to authoritative source files while preserving developer reminders.

## 2026-08-20

* **Model Runner Parameters**: Added `ModelOptions` struct supporting `temperature`, `top_p`, `top_k`, `num_ctx`, and `max_tokens` with request payload mappings for Ollama and OpenAI providers in [config.go](internal/engine/config.go), [llm.go](internal/engine/llm.go), [openai.go](internal/engine/openai.go), and CLI flags in [main.go](cmd/please/main.go).
* **OpenAI Reasoning Token Streaming**: Added parsing for `reasoning_content` and `reasoning` deltas in [openai.go](internal/engine/openai.go) to stream thinking tokens over OpenAI-compatible endpoints (DeepSeek-R1, Ollama `/v1`) to `thoughtChan`.
* **Automated Test Isolation**: Implemented `GetConfigDir()` respecting `PLEASE_CONFIG_DIR` in [config.go](internal/engine/config.go) and isolated all unit test suites (`t.Setenv("PLEASE_CONFIG_DIR", tmpDir)`), protecting user configs from test writes.
* **Configurable Workspace Directory**: Added `workspace_dir` setting to `Config` with `~` and `$HOME` environment variable expansion in [config.go](internal/engine/config.go), scoped tool sandboxing and command execution in [tool_defaults.go](internal/engine/tool_defaults.go), scoped persona context generation in [handlers.go](internal/tui/handlers.go), and added the `-w`/`--workspace` CLI flag.
* **Encryption Key & Redacted Display**: Added `/config key` management in [commands.go](internal/tui/commands.go) and ensured the configuration sheet masks encryption secrets (`•••••••• (configured)`).

## 2026-08-21

* **"Rewind & Edit" User Turn Navigation**: Implemented `navigateToNode()` in [chat.go](internal/tui/chat.go) utilized by `/jump` in [commands.go](internal/tui/commands.go) and Enter in [keys.go](internal/tui/keys.go) (`ModeMap`). Navigating to an existing user turn rewinds `CurrentID` to the preceding parent turn, clears succeeding chat history from the viewport, and pre-populates `TextInput` (and attached images) with the user turn's content for rapid branch editing. Assistant/system turn navigation retains direct jumping with an empty prompt box.
* **Server-Sent Events (SSE) Streaming API**: Implemented real-time streaming endpoint `POST /api/v1/chat/stream` in [stream.go](internal/server/stream.go) emitting typed `thought`, `token`, `tool_call`, `tool_result`, and `node_complete` events with iterative host tool execution loops up to configurable depth.
* **REST API v1 Suite & Bearer Auth**: Implemented complete DAG and node CRUD handlers (`/api/v1/graph`, `/api/v1/nodes`, `/api/v1/branches/{id}`, `/api/v1/supernodes`, `/api/v1/gc`, `/api/v1/tools`, `/api/v1/health`), CORS, and Bearer token auth middleware in [server.go](internal/server/server.go).
* **20-Year Internal PKI Certificate Generator**: Added `Generate20YearCerts` in [cert.go](internal/server/cert.go) to generate self-signed ECDSA Root CA and Server Leaf certificates valid for 7,300 days with SANs (`localhost`, `127.0.0.1`, `please.local`), eliminating SSL cert expiration friction for local and home network setups.
* **Engine Daemon & Cert CLI Subcommands**: Added `please serve` and `please cert generate` subcommands in [main.go](cmd/please/main.go) with flags for port, host, TLS, auto-certificate generation, and authentication tokens.
* **Schema Version Migration (v1 ➔ v2)**: Replaced fragile manual sync loops with a clean schema migration in [config.go](internal/engine/config.go) that auto-upgrades legacy flat configs on disk to namespaced `ServerConfig` and `ClientConfig` blocks on first load.
* **Remote Daemon SSE Provider**: Implemented `RemoteDaemonProvider` in [remote.go](internal/engine/remote.go) conforming to `LLMProvider`, consuming the `/api/v1/chat/stream` SSE protocol and demuxing thinking tokens, content chunks, and host tool calls over HTTP/TLS.
* **Conversational CLI Ergonomics (`please connect`)**: Added `please connect [url]` subcommand in [main.go](cmd/please/main.go) to launch the TUI in connected client mode with dynamic `[Connected: <url> 🟢]` title bar badges in [view.go](internal/tui/view.go), while preserving bare `please` as the default standalone TUI.
* **Segmented TUI Configuration Sheet & `/config remote`**: Updated `/config` in [commands.go](internal/tui/commands.go) to display a clean segmented view showing Active Session mode (`Standalone` vs `Connected`), `[ Server / Engine Backend ]`, and `[ Client / TUI Preferences ]`, along with `/config remote <url>` to adjust remote daemon endpoints on the fly.
* **Remote Daemon Storage Layer (`RemoteDaemonStorage`)**: Implemented `RemoteDaemonStorage` in [remote.go](internal/engine/remote.go) and enhanced `POST /api/v1/nodes` in [server.go](internal/server/server.go) to proxy node mutations and graph fetches over HTTP, enabling connected TUI clients to persist conversation nodes directly into the daemon's vault without local storage file dependencies.

## 2026-08-23

* **Turn Deduplication & Node ID Propagation**: Added `node_id` forwarding in `RemoteDaemonProvider.GenerateResponseStream` ([remote.go](internal/engine/remote.go)) and updated `handleChatStream` ([stream.go](internal/server/stream.go)) to reuse the client-generated user node, permanently eliminating ghost duplicate sibling branches.
* **Flattened Channel Multiplexing**: Refactored SSE stream handling in [stream.go](internal/server/stream.go) to use a symmetrical Go channel `nil`-ing select loop, guaranteeing race-free complete draining of content, thoughts, and tool calls.
* **Resilient SQLite Timestamp Scanning**: Extracted table-driven `parseFlexibleTimestamp()` in [storage.go](internal/engine/storage.go) supporting RFC3339Nano, standard SQLite timestamps, and sub-millisecond fractional timestamps across database loads and graph reconstruction.
* **Targeted Reasoning Token Folding**: Added per-node thought folding in [model.go](internal/tui/model.go), [chat.go](internal/tui/chat.go), and [keys.go](internal/tui/keys.go) with `Tab` / `Shift+Tab` / `/fold` keybindings. Renders sleek `▶ Thought Process (N chars) • [Tab to expand]` badges in scrollback while keeping live active thoughts 100% visible, with viewport offset anchoring to prevent scroll jumping.
* **Live Map Selection & Prune Resilience**: Updated `syncMapSelection()` in [chat.go](internal/tui/chat.go) and [events.go](internal/tui/events.go) to lock onto active `node.ID` rather than array indices, preventing cursor jitter during real-time remote graph growth and adding graceful fallback on remote branch pruning.
* **Budget-Aware Dynamic Context Retention**: Wires `num_ctx` (e.g. 128k for Gemma 4) into `BuildLLMContext()` in [service.go](internal/engine/service.go). Enforces 100% full fidelity (zero thought stripping, full observations) under 60% capacity, dynamically expands grace turns for moderate load, and engages protective decay only when crossing 85% capacity.
* **Emoji Turn Signatures ("Signats") & Persona Visual Identity**: Added `ExtractSignat()` in [signat.go](internal/engine/signat.go) and integrated signats (e.g. `🦉📚`, `🛠️💻`, `🧠📐`) across [service.go](internal/engine/service.go), [handlers.go](internal/tui/handlers.go), `/map` ASCII DAG tree visualization ([map.go](internal/tui/map.go)), and chat role headers ([chat.go](internal/tui/chat.go)).

## 2026-08-31

* **Write Tool Telemetry & Overwrite Semantics**: Enriched write and edit tools (`write_file`, `edit_file`, `patch_file`, `search_and_replace`) in [tool_defaults.go](internal/engine/tool_defaults.go) with concrete telemetry return strings (path, bytes, lines, action), added explicit `overwrite: bool` support to `write_file`, and updated tool execution guidelines in [handlers.go](internal/tui/handlers.go).
* **Daemon Wire Protocol Specification**: Authored authoritative client-agnostic protocol specification in [daemon_protocol_spec.md](docs/daemon_protocol_spec.md) covering REST v1 endpoints, Server-Sent Events (SSE) streaming lifecycle, 20-year PKI TLS handshake, and strict RFC 3339 timestamp normalization. Recorded workspace-level [ADR 002](../decisions/002-please-daemon-wire-protocol.md).

## 2026-09-01

* **Extended Multi-Turn Tool Runway**: Elevated the default multi-turn tool depth ceiling from 10 to 50 in [stream.go](internal/server/stream.go) and added configurable `max_tool_depth` in [config.go](internal/engine/config.go) via `ServerConfig.GetMaxToolDepth()`.
* **Ephemeral Tool Observation Compaction**: Tuned `BuildLLMContext()` in [service.go](internal/engine/service.go) to eagerly compact intermediate tool observations exceeding 1,000 bytes at `distance >= 2` into concise digests, preventing context clobbering over deep multi-turn sessions.
* **Model Autonomy & Scratchpad Steering**: Added execution guidelines to `generateSystemSupplement()` in [handlers.go](internal/tui/handlers.go) instructing the model on its extended turn runway and advising it to record essential discoveries in its intermediate thoughts.

## 2026-09-02

* **Dedicated Append Tool**: Added `append_file` tool in [tool_defaults.go](internal/engine/tool_defaults.go) with automatic line-boundary separation, directory creation, duplicate newline suppression, and rich telemetry.
* **Pruned Redundant Mutation Tools & Enhanced `edit_file`**: Removed duplicate tools `patch_file` and `search_and_replace` from [tool_defaults.go](internal/engine/tool_defaults.go). Enhanced `edit_file` to default to `replace_string` when `mode` is omitted with `search_block`/`replace_block` alias compatibility, establishing it as the single canonical in-place file mutation tool.
* **Deterministic Tool Ordering & KV Cache Stabilization**: Replaced non-deterministic Go map iteration in `ToolRegistry.GetTools()` ([tool.go](internal/engine/tool.go)) with a deterministic family sort (Sensory/Read $\rightarrow$ Mutate/Write $\rightarrow$ Execute). Eliminates prompt prefix jitter across turns, guaranteeing 100% Ollama KV cache reuse.
* **ToolCategory Taxonomy & Sandbox Policy Filtering**: Formalized `ToolCategory` (`CategorySensory`, `CategoryMutate`, `CategoryExecute`) on `Tool`, tagged all default tools, and implemented `GetToolsForPolicy()` in [tool.go](internal/engine/tool.go). Under `SandboxPolicyStrict`, execution tools (`execute_command`) are omitted from model context, while maintaining host shell binary whitelists in `sandbox.go`.

## 2026-09-03

* **Pure Root Persona & Active Perception Architecture ([ADR 003](../decisions/003-ephemeral-leaf-telemetry-pure-root-persona.md))**: Decoupled transient workspace environmental data from the Genesis DAG node. Root nodes (`RoleSystem`) in SQLite persist 100% pure persona, keeping Node 0 pristine. Following empirical live testing with George (where synthetic leaf bumpering caused intent pollution, recitation bias, and cognitive freeze during cross-directory file reading), leaf bumpering was cleanly removed from `BuildLLMContext()` in [service.go](internal/engine/service.go). Human turns remain 100% sacred and un-bumpered, while the agent relies on its deterministic `CategorySensory` tools (`list_directory`, `read_file`, `grep_search`) for active, on-demand perception.
* **User Configuration for Signat Features & Layered Genesis Prompt**: Added `signat_steering` boolean to `ServerConfig` (defaulting to `false`) and runtime `/config signats on|off` command. When disabled, models operate in a distraction-free mode (zero emoji instructions, emojis omitted from prompt context), while the engine silently derives semantic signats (`deriveSilentSignat()`) from `ToolCategory` (`CategorySensory` $\rightarrow$ `🔍📜`, `CategoryMutate` $\rightarrow$ `🛠️💻`, `CategoryExecute` $\rightarrow$ `🧪⚡`, `Thought` $\rightarrow$ `🧠📐`, `Dialogue` $\rightarrow$ `💬💭`) for 100% TUI and companion Subway Map coverage. When enabled, a layered Genesis prompt overlay (`SignatSteeringContract`) attaches dynamically to `messages[0]` during `BuildLLMContext()`, preserving pure SQLite root storage and KV prefix cache invariants while allowing optional narrative roleplay.

## 2026-09-04

* **Pruned `inspect_image` & Excised Stable Diffusion Metadata Chain**: Retired the `inspect_image` tool from [tool_defaults.go](internal/engine/tool_defaults.go) and [tool.go](internal/engine/tool.go), removing an esoteric, non-visual tool from the agent's turn 0 system prompt. Completely deleted the legacy Stable Diffusion PNG chunk parser ([metadata.go](internal/engine/metadata.go), [metadata_test.go](internal/engine/metadata_test.go)), the `-inspect-image` flag in [main.go](cmd/please/main.go), the `/parameters` and `/info` slash commands in [commands.go](internal/tui/commands.go), and SD prompt text injections in [service.go](internal/engine/service.go) and [chat.go](internal/tui/chat.go).
* **Preserved Clean Multimodal Vision & Enhanced Live-Fire Testing**: Retained full multimodal image attachment support (`node.Images`, `/image <path>`, `AttachImages()`, and raw image payload transmission to vision-capable providers). Enhanced the live-fire test suite in [llm_test.go](internal/engine/llm_test.go) with a clean `simulateImageTurn()` routine that prompts George to reflect on his portrait in [Lore/George_image.png](Lore/George_image.png) as Lore-Warden of the Scriptorium without polluting test logs with base64 data.

## 2026-09-05

* **Structured Peripheral Telemetry & Attentional De-weighting ([ADR 003](../decisions/003-ephemeral-leaf-telemetry-pure-root-persona.md))**: Implemented the synthesized peripheral telemetry architecture. Added [internal/engine/telemetry.go](internal/engine/telemetry.go) to derive bounded, low-entropy environmental telemetry (`cwd`, `git_branch` with 200ms timeout, `local_time`, workspace orientation `index_file`, and optional client editor telemetry `active_file`/`cursor_line`) formatted into isolated XML envelopes (`<USER_REQUEST>` and `<ADDITIONAL_METADATA>`). Layered an invariant `AmbientTelemetryContract` dynamically onto `messages[0]` in `BuildLLMContext()`, instructing the model to treat metadata as passive peripheral context without recitation bias. Projected the envelope strictly onto the active leaf user turn while keeping historical turns and SQLite conversation logs 100% sacred and un-bumpered. Added `ambient_telemetry` to `ServerConfig`, runtime `/config telemetry on|off` command in TUI, wire protocol ingestion in [stream.go](internal/server/stream.go), and comprehensive unit tests.
* **Modular Tools Subsystem & Sandbox Extraction ([ADR 005](decisions/005-modular-tools-extraction.md))**: Extracted and decomposed the host tool execution runtime, sandbox validation, and default tools from the 765-line `tool_defaults.go` monolith in [internal/engine](internal/engine/) into a dedicated, decoupled [internal/tools](internal/tools/) package with discrete domain files (`registry.go`, `sandbox.go`, `fs.go`, `search.go`, `exec.go`, `defaults.go`). Shrank the `internal/engine` tool footprint from 1,499 lines down to 175 lines via zero-breaking Go type aliases and convenience delegation on `Manager.ExecuteToolCall` and `Manager.RegisterDefaultTools`. Comprehensive test suites verified 100% green across all packages.

## 2026-09-06

* **Alternate Screen Buffer TUI Lifecycle**: Enabled `tea.WithAltScreen()` for both standalone and connected client TUI sessions in [main.go](cmd/please/main.go). Restores the terminal scrollback buffer cleanly upon exit without leaving frozen TUI chrome or box drawing characters behind.
* **Custom Configuration File Flag (`-c, --config`) & Hermetic Isolation**: Reassigned the `-c` flag from the redundant TUI shorthand to `-config <path>` across standalone, `serve`, and `connect` commands in [main.go](cmd/please/main.go) (preserving `--chat` for backwards compatibility). Implemented `LoadConfigFile` in [config.go](internal/engine/config.go) with automatic schema migration for flat test configuration files (mapping `sandbox_policy`, `signat_steering`, and `ambient_telemetry`), enabling 100% hermetic isolation when pairing custom configs (`-c ./livefire.json`) with isolated database vaults (`-v ./test_vault/livefire.db`).

## 2026-09-07

* **Modular LLM Providers Subsystem Extraction ([ADR 006](decisions/006-modular-providers-extraction.md))**: Extracted all LLM provider drivers (`OllamaProvider`, `OpenAIProvider`, `RemoteDaemonProvider`, `MockLLMProvider`), wire serialization protocols, and core message contracts from `internal/engine` into a dedicated [internal/providers](internal/providers/) package (`provider.go`, `options.go`, `ollama.go`, `openai.go`, `remote.go`, `mock.go`). Decoupled `RemoteDaemonStorage` into [storage_remote.go](internal/engine/storage_remote.go) to maintain strict separation between storage and provider runtimes. Replaced the 1,350-line provider footprint in `internal/engine` with zero-breaking Go type aliases (`LLMProvider`, `Message`, `Role`, `ToolCall`, `ModelOptions`), achieving a strict acyclic dependency hierarchy (`tools` $\rightarrow$ `providers` $\rightarrow$ `engine` $\rightarrow$ `server`/`tui`) with 100% test passage across all packages.
* **Documentation Relocation to `docs/`**: Moved [context_resonance.md](docs/context_resonance.md) and [natural_pacing.md](docs/natural_pacing.md) from the root workspace directory into `docs/`, updating navigation links in [index.md](index.md), [GEMINI.md](GEMINI.md), and autonomous test primers in [llm_test.go](internal/engine/llm_test.go).
* **Endpoint URL Normalization**: Implemented `NormalizeOllamaEndpoint` and `NormalizeOpenAIEndpoint` in [internal/providers](internal/providers/) and wired them into `NewOllamaProvider`, `NewOpenAIProvider`, and the TUI `/config endpoint` handler. Automatically handles missing URL schemes, trailing slashes, bare hostnames, and base paths (`/v1` $\rightarrow$ `/v1/chat/completions`, host $\rightarrow$ `/api/chat`), removing routing papercuts for local runners and custom proxies.
* **Multi-Session Daemon Concurrency Architecture ([ADR 007](decisions/007-multi-session-daemon-branch-concurrency.md))**: Documented the architectural analysis of multi-client concurrency against `please serve`, identifying critical failure modes in TUI cursor hijacking (`EventNodeSaved`), compaction temporal rug-pulls across branched lineages, and workspace filesystem contention during tool execution. Proposed a phased roadmap for session head namespacing, branch-scoped compaction, and worktree sandboxing.
* **Multi-Session Stabilization & Camera Decoupling (ADR 007 Phase 1)**: Decoupled TUI camera control from remote `EventNodeSaved` broadcasts in [internal/tui/events.go](internal/tui/events.go), preventing active client viewports from being yanked when other sessions advance their branches. Introduced explicit `SessionID` generation and `X-Please-Session-ID` header transmission across `RemoteDaemonProvider` ([internal/providers/remote.go](internal/providers/remote.go)), `RemoteDaemonStorage` ([internal/engine/storage_remote.go](internal/engine/storage_remote.go)), and the TUI SSE event stream. Added protection against system root pruning in `PruneBranch` ([internal/engine/service.go](internal/engine/service.go)).
* **Modular Subsystems Roadmap ([ADR 008](decisions/008-modular-config-extraction.md), [ADR 009](decisions/009-modular-storage-extraction.md), [ADR 010](decisions/010-pure-dag-graph-extraction.md))**: Established the architectural blueprint for the final stages of the `v0.1.x` code redistribution runway leading to `v0.2.0`. Outlined the modular extraction of configuration models (`internal/config`), persistence and vault encryption (`internal/storage`), and the pure in-memory conversation DAG (`internal/graph`), completing a strictly acyclic dependency graph across Please.

## 2026-09-08

* **Modular Configuration Subsystem Extraction ([ADR 008](decisions/008-modular-config-extraction.md))**: Extracted application configuration schemas (`Config`, `ServerConfig`, `ClientConfig`), directory resolution (`GetConfigDir`), schema migrations (v1 $\rightarrow$ v2), and options parsing from the 411-line `internal/engine/config.go` into a dedicated, leaf [internal/config](internal/config/) package. Replaced the `internal/engine` implementation with clean, zero-breaking Go type aliases and forwarded constructors (`NewDefaultConfig`, `LoadConfig`, `LoadConfigFile`, `GetConfigDir`).
* **Boolean Preference Naming Alignment (`EnableNaturalPacing`)**: Aligned client streaming pacing method naming with server preference conventions (`EnableSignatSteering`, `EnableAmbientTelemetry`), introducing `EnableNaturalPacing()` on `ClientConfig` and `Config` while retaining `IsPacingEnabled()` as a 100% backward-compatible alias. Updated all TUI call sites in [streaming.go](internal/tui/streaming.go) and [commands.go](internal/tui/commands.go).
* **Pure In-Memory DAG Graph Subsystem Extraction ([ADR 010](decisions/010-pure-dag-graph-extraction.md))**: Extracted the conversation `Node` data contracts, role definitions, and the thread-safe `Graph` DAG collection from `internal/engine` into a dedicated, zero-I/O leaf package [internal/graph](internal/graph/) (`node.go`, `graph.go`, `graph_test.go`). Replaced the `internal/engine` implementation with zero-breaking Go type aliases (`Node = graph.Node`, `Graph = graph.Graph`, `Role = graph.Role`, `NewGraph = graph.NewGraph`, `ErrNodeNotFound = graph.ErrNodeNotFound`), decoupling the foundational conversation tree from execution runtimes and unlocking clean storage abstraction in ADR 009.
* **Modular Storage & Vault Subsystem Extraction ([ADR 009](decisions/009-modular-storage-extraction.md))**: Extracted all persistence drivers (`SQLiteStorage`, `JSONLStorage`, `RemoteDaemonStorage`) and AES-256-GCM vault encryption (`EncryptField`, `DecryptField`) from `internal/engine` into a dedicated [internal/storage](internal/storage/) package (`storage.go`, `sqlite.go`, `jsonl.go`, `remote.go`, `crypto.go`). Freed `internal/engine` from all SQLite database driver (`modernc.org/sqlite`), SQL transaction, and cryptographic dependencies, providing zero-breaking Go type aliases (`Storage`, `SQLiteStorage`, `JSONLStorage`, `RemoteDaemonStorage`) and forwarded constructors for 100% backward compatibility.
* **Robust Tool Failure Signaling & Disambiguation**: Fixed silent error swallowing in `edit_file` across `replace_string` and `insert_after` modes by returning genuine Go errors instead of non-error strings with `err == nil`. Added zero-match detection in `replace_regex` to prevent false positive success reports, rejected empty search strings, and added multi-match ambiguity detection (`strings.Count > 1`) requiring unique context lines to avoid accidental mutations. Added directory validation to `read_file` to cleanly direct models to `list_directory`.
* **Named Session Heads & Branch Concurrency Guards ([ADR 007 Phase 2](decisions/007-multi-session-daemon-branch-concurrency.md))**:
    * **Named Session Heads in Vault Storage**: Introduced human-friendly named session heads (`main` by default, e.g. `felicia`, `experiment`, `docs`) persisted in a `sessions` table in SQLite (`id`, `head_node_id`, `updated_at`) and JSONL/Remote proxies, with `SaveSessionHead`, `GetSessionHead`, and `ListSessions` added to the `Storage` interface.
    * **Session-Aware Startup & Precise Resume Mechanics**: Extended `ClientConfig` and CLI flags (`--session <name>`) to resolve session names and resume directly at that session's `head_node_id`, completely eliminating cross-session camera/cursor jumping and restoring exact historical continuity for both standalone `please` and connected `please connect` clients.
    * **Compaction & Pruning Guards**: Hardened `PruneBranch` and `CompactRangeWithDirective` in `engine.Manager` by dynamically querying all active session heads from storage. Built ancestor protection sets via `Graph.GetPath(headID)` so that no node in the active lineage of *any* active session head can ever be pruned, deleted, or detached by another session's compaction.
    * **Daemon REST & SSE Endpoints**: Added `GET /api/v1/sessions`, `GET /api/v1/sessions/{id}`, and `POST /api/v1/sessions` daemon endpoints. Connected SSE streaming automatically tracks session heads on turn completion.
    * **TUI Session Commands**: Added `/session` status inspection, `/session list` overview, and `/session switch <name>` hot-swapping inside the interactive TUI.

## 2026-09-09

* **Diagnostic CLI Subcommands (`please inspect` & `please context`)**: Added `please inspect` to dump comprehensive SQLite and in-memory DAG diagnostics (node count, role distributions, head pointers, tool calls, and observations), and `please context` to output the exact, resonance-pruned message slice sent to the LLM provider, providing operators and agents with instant ground-truth visibility into active conversation state.
* **Actionable `read_file` Pagination & Expanded Byte Budget**: Doubled the default single-read budget from 32 KB to 64 KB in [fs.go](internal/tools/fs.go) and enriched truncated file read headers with actionable directives (e.g. `[Lines 1-64 of 131 (Showing 26.7 KB) (Byte budget reached; 67 lines remaining. To read further, call read_file with path: "...", offset: 65)]`), eliminating guesswork for continuation reads.
* **Non-Destructive SQLite Upsert & Observation Preservation**: Diagnosed and eliminated the critical "empty file read" race condition in [sqlite.go](internal/storage/sqlite.go). Replaced destructive `INSERT OR REPLACE INTO nodes` with `ON CONFLICT(id) DO UPDATE SET observations = CASE WHEN excluded.observations IS NOT NULL AND excluded.observations != 'null' AND excluded.observations != '[]' THEN excluded.observations ELSE nodes.observations END`. Prevents subsequent segment or thought saves with empty in-memory observations from wiping completed tool observations to `NULL` in the database vault.
* **Strict `ToolCallID` Context Pairing**: Refactored `BuildLLMContext` in [service.go](internal/engine/service.go) to index observations by `ToolCallID` (`obsMap[tc.ID]`) rather than array indices, guaranteeing deterministic pairing between tool calls and their corresponding outputs across interleaved streaming segments.
* **Compacted Observation Banner Retention**: Implemented `formatCompactedToolObservation()` in [service.go](internal/engine/service.go). When aging tool observations are compacted at `distance >= 2`, leading pagination headers (such as line counts and continuation offsets) are preserved in the prompt summary, allowing the model to remember pagination positions without retaining large file bodies.

## 2026-09-10

* **State Machine Demarcation & Multi-Turn Harness Extraction ([ADR 007 Phase 2+](decisions/007-multi-session-daemon-branch-concurrency.md))**:
    * **The Multi-State Machine Realization**: Identified an architectural tension where responsibility for marshalling the model was fragmented across Bubbletea commands, the daemon's HTTP streaming loop, SQLite syncs, and the model's own token generation. Discovered that the TUI's rock-solid stability was an artifact of Bubbletea's single-threaded event loop, while the daemon's concurrent HTTP goroutines were causing state tearing across shared in-memory graph pointers and storage transactions.
    * **Canonical `SessionHarness` ([internal/engine/harness.go](internal/engine/harness.go))**: Unified the multi-turn agent execution lifecycle (`BuildLLMContext` $\rightarrow$ `GenerateResponseStream` $\rightarrow$ `ExecuteToolCall` $\rightarrow$ `UpdateAssistantObservations` $\rightarrow$ `ExtractSignat` $\rightarrow$ `SaveSessionHead`) into a single, canonical engine runner. Emits typed events (`token`, `thought`, `tool_call`, `tool_result`, `node_complete`, `error`) over an asynchronous channel. Validated with comprehensive unit tests in [harness_test.go](internal/engine/harness_test.go).
    * **Per-Session Actor Mailboxes ([internal/server/session_actor.go](internal/server/session_actor.go))**: Introduced dedicated `SessionActor` workers in the daemon. Each named session (`main`, `session-alpha`, `beta`) owns a private, serialized FIFO queue. Incoming requests for the same session execute strictly sequentially, completely replicating Bubbletea's single-threaded stability inside the daemon and preventing observation stomping during rapid follow-ups.
    * **Reactive SSE Event Pump**: Slashed [stream.go](internal/server/stream.go) by over 50%, transforming `handleChatStream` from a complex, 457-line state machine into a thin, reactive SSE pump that forwards events from the session actor's channel.
    * **Livefire Multi-Session Validation**: Successfully validated simultaneous multi-session operations (`alpha` and `beta` running concurrently against `please serve -c ./livefire.json`) and autonomous narrative vectors (`make test-livefire`), with 100% test passage across the repository.
    * **Unified Standalone TUI Convergence ([internal/engine/local_provider.go](internal/engine/local_provider.go))**: Conformed standalone `please` to the canonical `SessionHarness` architecture by introducing `LocalHarnessProvider`. Adapts `SessionHarness` to the standard `Provider` / `LLMProvider` interface, allowing the interactive Bubbletea model to stream tokens, thoughts, tool executions, and state transitions in-process with identical mechanics to a remote daemon client. Preserves natural token pacing, thought folding, and session head routing while eliminating parallel execution logic between CLI modes.
    * **Git Worktree Sandboxing Subsystem ([ADR 007 Phase 3](decisions/007-multi-session-daemon-branch-concurrency.md))**:
        * **Dedicated Leaf Package ([internal/worktree](internal/worktree/))**: Implemented `worktree.Manager` encapsulating Git repository detection, deterministic collision-resistant repo hashing, worktree provisioning, branch mapping (`please/<session-id>`), listing, and pruning.
        * **Graceful Degradation & Opt-in Mechanics**: Default remains `worktree_isolation: false`. If enabled via `--worktree` or config but `git` is absent or the workspace is untracked, gracefully falls back to standard workspace execution without interrupting turns.
        * **Out-of-Tree Storage**: Provisions worktrees under `~/.config/please/worktrees/<repo-hash>/<session-id>` (or macOS Application Support), preventing language servers (`gopls`, `tsserver`), IDE file watchers, and grep tools from indexing duplicate code checkouts.
        * **Manager Cloning & Scoped Tool Registries**: Added `Manager.CloneWithWorkspace` in [internal/engine/service.go](internal/engine/service.go). Allows session actors and local harness providers to bind session-isolated tool registries (`read_file`, `write_file`, `edit_file`, `exec`, `search`) to independent worktrees while sharing the singular SQLite conversation vault.
        * **Path Virtualization**: Enhanced `ValidateSafePath` in [internal/tools/sandbox.go](internal/tools/sandbox.go) to automatically rebase absolute repository paths referencing the primary checkout into the active worktree root.
        * **Interactive TUI Controls**: Added `/worktree` status overview, `/worktree list` registry display, `/worktree remove <session>` cleanup, and `/config worktree on|off` dynamic toggling in [internal/tui/commands.go](internal/tui/commands.go).

## 2026-09-17

* **Agent Client Protocol (ACP) Support & Interactive Consent Gate ([ADR 012](decisions/012-agent-client-protocol-support.md))**:
    * **Universal Code Editor Interoperability**: Implemented full Agent Client Protocol (ACP) support using `github.com/coder/acp-go-sdk v0.13.5`, enabling `please` to integrate as an external coding agent across modern IDEs (Zed, JetBrains, Xcode).
    * **Dedicated Subcommand (`please acp`)**: Added CLI entrypoint `please acp` with strict stdout hygiene (standard output reserved exclusively for framed JSON-RPC 2.0 messages; all diagnostic logging and errors routed to `os.Stderr`).
    * **Core Protocol Adapter ([internal/acp](internal/acp/))**: Created package implementing the 11-method `acp.Agent` contract (`Initialize`, `NewSession`, `ListSessions`, `ResumeSession`, `Cancel`, `CloseSession`, `SetSessionMode`, `SetSessionConfigOption`, `Authenticate`, `Logout`, `Prompt`), bridging ACP content blocks, session modes, and streaming events to `SessionHarness`.
    * **Unified Presentation-Agnostic Permission Gate**: Introduced `PermissionGate` hook in `SessionHarness` (`internal/engine/harness.go`). Pauses tool execution on gated/interactive tools (`tool.Interactive` or `CategoryExecute`) and queries human authorization. Under ACP, delegates to `conn.RequestPermission` with options (`allow_once`, `allow_always`, `reject_once`).
    * **Interactive TUI Operator Ergonomics**:
        * Added top-level `/sandbox` command (`/sandbox`, `/sandbox strict`, `/sandbox standard`, `/sandbox permissive`) for instant security perimeter inspection and mode switching.
        * Added persistent, color-coded security badges to the footer status bar (`[🔒 STRICT]`, `[🛡️ STANDARD]`, `[⚠️ PERMISSIVE]`).
    * **Xcode Integration & Multicall Binary Support**: Enabled native Xcode Agent registration by recognizing `please-acp` (`os.Args[0]`), allowing direct GUI registration without an "Arguments" field in Xcode. Updated `Makefile` to install `please-acp` symlink. Verified end-to-end against Apple Xcode with live DAG streaming.
    * **Xcode IDE Quarantine Shim, Sacred Voice & Session Genesis Isolation**: Implemented [internal/acp/xcode_shim.go](internal/acp/xcode_shim.go) to act as an acoustic damper on Xcode's preamble injection. Drops phantom tool directives (`XcodeRead`, `XcodeWrite`), virtual project manifests, and `<system-reminder>` XML static into `/dev/null` (strictly never persisted in SQLite `vault.db` or re-injected into LLM turns). Surgically extracts code selection snippets and line ranges into ADR 003 ambient telemetry (`<ADDITIONAL_METADATA>`) alongside active file and cursor lines, keeping `Node.Content` 100% sacred human voice. Updated `SessionHarness` to branch dedicated ACP sessions (`session/new`) cleanly from `GetSystemRoot()` rather than snapping to the interactive TUI's active playhead, preventing ghost continuations across new sessions.
    * **Comprehensive Testing**: Validated stdio protocol exchange, capability handshake, session lifecycle, token/thought streaming, and permission approval/denial flows with hermetic unit tests, in-memory pipe integration tests, and live binary E2E testing against Xcode and Ollama.

## 2026-09-19

* **Acoustic Theatrics, Phonic Staging & Talon-Tap Telemetry ([ADR 013](decisions/013-acoustic-theatrics-phonic-staging-and-talon-tap-telemetry.md))**:
    * **Ancient Terminal Telemetry (ASCII 0x07 / `\a`)**: Implemented non-blocking terminal bell cues (`\a`) via `BellCmd()` in [internal/tui/bell.go](internal/tui/bell.go) writing to `os.Stderr`. Avoids CGo audio libraries and desktop notification fatigue, delegating acoustics and visual flashes directly to the user's terminal emulator (Ghostty, iTerm2, WezTerm, Terminal.app).
    * **Phonic Staging**: Enforced strict boundary conditions in [internal/tui/streaming.go](internal/tui/streaming.go)—the bell only sounds when the model relinquishes conversational control to the user (turn conclusion, unrecoverable streaming error, or pausing at an interactive tool consent gate). Completely silent during intermediate autonomous tool loops and streaming tokens. Guaranteed to wait until the `NaturalPacing` buffer completely drains to the viewport before firing.
    * **Configuration & Scripting Overrides**: Added `BellOnTurnComplete` to `ClientConfig` in [internal/config/config.go](internal/config/config.go) (defaults to `true`). Honors `NO_BELL=1` and `PLEASE_BELL=0` environment variables for script/CI silence.
    * **Operator Ergonomics**: Added interactive `/bell` slash command (`/bell`, `/bell on`, `/bell off`) and `/config bell <on|off>` dynamic toggle with ephemeral status notifications in [internal/tui/commands.go](internal/tui/commands.go).
    * **Hermetic Testing**: Designed injectable `BellWriter` redirected during test execution, ensuring 100% silent, hermetic CI runs that assert on escape sequence emission without ringing developer terminals.

## 2026-09-30

* **v0.3.0 Strategic Architecture Roadmap ([docs/roadmap_v0.3.0.md](docs/roadmap_v0.3.0.md))**:
    * Formulated the strategic v0.3.0 roadmap anchored to a core Self-Hosting North Star: establishing the `please` local execution stack as a dependable development partner capable of indexing, researching, and surgically editing its own codebase.
    * Structured four sequentially ordered architectural pillars: Lifecycle Convergence (Pillar 1), Cache-Stable Context Shaping (Pillar 2), Three-Tier Memory & Vault Compaction (Pillar 3), and Native Delegated Multi-Agent Topologies (Pillar 4).
* **Execution Lifecycle Convergence & Canonical Harness Standardization ([ADR 019](decisions/019-lifecycle-convergence-and-canonical-harness-standardization.md))**:
    * Established `SessionHarness` (`internal/engine/harness.go`) as the sole authoritative execution pipeline across all presentation layers (standalone TUI, headless daemon, and ACP).
    * Deprecated redundant TUI tool-dispatching loops (`executeToolsCmd`, `tools_handlers.go`), in-flight state tracking (`PendingToolCalls`, `InterleavingNodeID`), and synthetic metadata segment slicing (`node.Metadata["segments"]`).
    * Standardized the Conversational Turn as the singular unit of reality, binding acoustic yield telemetry strictly to human attention states (`AwaitingConsent 🔔` and `TurnComplete 🔔`).
* **Cache-Stable Context Shaping & Pure Prompt Projections ([ADR 020](decisions/020-cache-stable-context-shaping-and-pure-prompt-projections.md))**:
    * Formalized the `ContextShaper` domain interface as a pure, read-only mathematical projection ($\text{DAG Path} \longrightarrow \text{Messages}$) with zero storage side effects.
    * Completely retired wall-clock time (`time.Since`, `deltaMinutes`) from context calculations, eliminating "lunch-break amnesia" in favor of pure topological step distance ($\Delta d$) and token capacity pressure.
    * Established the Monotonic Prefix Invariance contract (PINNED Genesis root + frozen historical asymptote), eliminating token shivering and unlocking near-instant KV-cache prefill reuse across local inference engines.
    * Specified standard projection strategies: `sigmoid` (recommended default with active plateau and stable floor), `window` (strict K-turn sliding window), and `exponential` (legacy resonance refactored without wall-clock decay).
* **Tiered Sensory Storage, Observation Compaction & Vault Hygiene ([ADR 021](decisions/021-tiered-sensory-storage-and-observation-compaction.md))**:
    * Formalized the complete Three-Tier Memory Architecture: Working Prompt Buffer (L1 in RAM), Sensory Observation Vault (L2 in SQLite `nodes`), and Cybernetic Semantic Store (L3 in SQLite `memories`).
    * Introduced Observation Compaction (Decay at Rest): evicting raw file and command payloads on cold ancestor turns into lightweight, immutable Observation Receipts (saving 90%+ vault bytes while preserving provenance, tool names, paths, lines, and content hashes).
    * Wired observation compaction into explicit turn compaction (`/compact`), background GC cycles (`please gc`), and in-flight horizon checks, preserving full AES-256-GCM vault encryption.

## 2026-10-01

* **Smart Receipts & Addressable Observation Paging ([ADR 021](decisions/021-tiered-sensory-storage-and-observation-compaction.md))**:
    * **Virtual Memory Context Paging**: Recalibrated ADR 021 to resolve the false dilemma between in-context token bloat and irreversible observation amnesia.
    * **Deterministic Smart Receipts**: Formatted in-context tool observations into deterministic, immutable receipts (`obs_<hash>`) capturing provenance, status codes, line counts, and 1-line error banners, slashing prompt token overhead by 90%+ while preserving KV-cache prefix invariance.
    * **Out-of-Band Telemetry Storage**: Retained raw command execution stdout/stderr out-of-band in a compressed SQLite `observation_blobs` table, while anchoring file reads directly to the host filesystem.
    * **The Dereference Primitive (`inspect_receipt`)**: Introduced a sensory inspection tool enabling agents to page exact telemetry lines or regex-filtered slices from past receipts on-demand into their current forward pass without intermediate token bloat.
* **Native Delegated Multi-Agent Topologies & Worktree Isolation ([ADR 022](decisions/022-native-delegated-multi-agent-topologies.md))**:
    * **In-Engine Delegation Tool (`spawn_subagent`)**: Established native delegation allowing an active parent agent to dispatch focused research, benchmarking, or refactoring tasks out-of-band.
    * **Physical Sandboxing via Git Worktrees**: Leveraged `worktree.Manager` ([ADR 007](decisions/007-multi-session-daemon-branch-concurrency.md)) to provision isolated worktree branches (`subsession/<parent>/<sub>`), protecting the human operator's checkout from speculative edits, failed builds, and dirty git indexes.
    * **Execution Lifecycle (Single Turn, Bounded Steps)**: Formalized child subagent lifecycle as a single conversational turn bounded strictly by `max_steps` (default 10, max 25), with termination upon clean yield or step budget exhaustion.
    * **Context Shielding (Synthesized Perception)**: Shielded the parent's context window from subagent intermediate tool noise; the child's internal steps reside in its own DAG, returning only a high-level `ToolObservation` synthesis to the parent.
    * **Memory Scoping & Anti-Recursion**: Permitted read-only access to `ScopeWorkspace` memories with session-private writes (`ScopeSession`), and enforced a strict delegation depth ceiling of 1 (subagents cannot invoke `spawn_subagent`).

## 2026-10-03

* **Pillar 1 Implementation: Canonical Harness Convergence & Interactive Permission Gate ([ADR 019](decisions/019-lifecycle-convergence-and-canonical-harness-standardization.md))**:
    * Unified all TUI execution onto `LocalHarnessProvider` and `SessionHarness`, retiring redundant TUI state loops (`tools_handlers.go`, `executeToolsCmd`, `PendingToolCalls`, `InterleavingNodeID`).
    * Bridged `PermissionGate` to Bubble Tea via `ApprovalReqChan` on `LocalHarnessProvider`, enabling interactive approval modals (`/confirm`, `/cancel`) during harness streaming while preserving presentation agnosticism.
    * Updated `handleLLMStreamFinished` and dialogue intervention keys to cancel pending tool approvals cleanly and retain error telemetry in nodes without graph corruption.
* **Pillar 2 Implementation: Cache-Stable Context Shaping & Pure Prompt Projections ([ADR 020](decisions/020-cache-stable-context-shaping-and-pure-prompt-projections.md))**:
    * Extracted the `ContextShaper` domain interface into [shaper.go](internal/engine/shaper.go) as a pure read-only mathematical projection ($\text{DAG Path} \times \text{Budget} \longrightarrow \text{Prompt Messages}$) with zero storage side effects.
    * Completely eliminated wall-clock time (`time.Since`, `deltaMinutes`) from resonance decay, retiring "lunch-break amnesia" in favor of pure topological step distance ($\Delta d$).
    * Implemented `SigmoidShaper` (logistic S-curve with active plateau and stable floor), `WindowShaper` (strict $K$-turn boundary), and `ResonanceShaper` (pure topological decay).
    * Enforced Monotonic Prefix Invariance: pinned Genesis root + initial user goal and settled historical ancestor nodes onto immutable token baselines, maximizing KV-cache prefill reuse.
    * Added `context_shaper` configuration key to `ServerConfig`, v1-to-v2 migration, and hermetic tests in [shaper_test.go](internal/engine/shaper_test.go).
* **Pillar 3 Implementation: Tiered Sensory Storage & Smart Receipts ([ADR 021](decisions/021-tiered-sensory-storage-and-observation-compaction.md))**:
    * Added compressed out-of-band telemetry storage in SQLite via `observation_blobs` table with automatic gzip compression and non-destructive legacy read-through.
    * Defined content-addressable `SmartReceipt` (`obs_<hash>`) with sensory banner extraction in [receipt.go](internal/engine/receipt.go).
    * Implemented sensory `inspect_receipt` tool in [receipt.go](internal/tools/receipt.go) providing 1-indexed line paging, regex grep filtering, and fallback resolution.
    * Wired `SessionHarness` tool execution loop to persist raw telemetry out-of-band and emit deterministic receipts into historical prompt contexts.
    * Updated `please inspect` diagnostic scorecard with receipt identification badges.
* **Pillar 3 Polish: Strongly Typed Sensory Observation Boundary**:
    * Evolved `ToolObservation` in [models.go](internal/domain/models.go) to a dual-nature container holding typed `Receipt *SmartReceipt`, `BlobID string`, `ExitCode *int`, and `Error string`, while keeping `Result string` as the backward-compatible rendered wire projection.
    * Replaced string prefix sniffing (`[Receipt obs_...`) in `ContextShaper` and `please inspect` with direct struct access, while maintaining full SQLite and JSON backward compatibility for legacy records.
* **Sensory Tool Hygiene: Binary File Skipping & Grep Traversal Fix ([internal/tools/sense.go](internal/tools/sense.go))**:
    * Fixed bug where `GrepSearchTool` capped directory traversal at 100 total files instead of 100 matching lines, preventing models from grepping across repositories with >100 files.
    * Added `isBinaryFile()` detection: skipping SQLite databases (`.db`, `.sqlite`, `.db-wal`), archives, images, compiled binaries, and files containing null bytes in the first 512 bytes.
    * Automatically skip `.please` internal runtime directories during directory walks.
    * Replaced error returns with clean truncation footers (`... [truncated: first N shown]`) using `filepath.SkipAll`.
* **Intra-Turn Working Memory Continuity & Cumulative Loop Breaker**:
    * Attached in-flight reasoning (`Thought`) from intermediate assistant segments to active assistant messages in `SessionHarness.ExecuteTurn` ([harness.go](internal/engine/harness.go)). Solves reasoning model (Gemma 4, DeepSeek-R1) amnesia where empty `content` on intermediate tool calls caused the model to lose track of its plan and re-read identical files in a loop.
    * Mapped `m.Thought` to `Thinking` and `Reasoning` fields in [ollama.go](internal/providers/ollama.go) and [openai.go](internal/providers/openai.go).
    * Added fallback `[Action Intent: <firstLine>]` when assistant message `content` is empty before tool dispatch.
## 2026-10-07

* **v0.3.1: Ergonomics, Nested Repository Delegation & Pure DAG Compaction**:
    * **Repository-Aware Worktree Delegation (`target_dir`)**:
        * Added optional `target_dir` parameter to `spawn_subagent` and `reconcile_subagent` in [delegate.go](internal/tools/delegate.go) and [delegate.go](internal/engine/delegate.go).
        * Allows parent agents operating in meta-workspaces (e.g. `$HOME/Code/`) to delegate subagent execution directly into nested Git repositories (`target_dir: "please"`), provisioning isolated worktrees from the subproject's own Git object store rather than the parent workspace.
        * Enforced workspace path confinement to prevent traversal (`..`) outside the parent workspace root.
        * Maintained the "One Vault" invariant: SQLite storage/vault remains unified in the parent workspace while Git worktree isolation branches cleanly inside the target repository.
        * Automated repository resolution in `reconcile_subagent` and `inspect_subagent` via session metadata caching.
    * **Pure DAG Compaction (`CompactRange`)**:
        * Purified `/compact` in [service.go](internal/engine/service.go) to focus exclusively on conversational reduction and milestone supernode synthesis.
        * Excised the automatic `MEMORIES:` extraction prompt and auto-save database mutations from `CompactRangeWithDirective`, preventing compaction from silently generating redundant records in the SQLite knowledge vault.
        * Affirmed separation of concerns: DAG compaction lightens token weight; memory curation is managed explicitly by the agent or operator.
    * **Non-Punitive `read_file` Continuation Telemetry**:
        * Refactored pagination banners in [sense.go](internal/tools/sense.go) to replace stop-signal phrasing (`(Limit reached; ...)` and `(Byte budget reached; ...)`) with neutral, informative coordinates (`— N lines remaining (offset: X to continue)`).
        * Eliminates premature model truncation and task abandonment during sequential file reads.

## 2026-10-08

* **Sensory Memory Deletion Telemetry & No-Op Prevention**:
    * Defined `ErrMemoryNotFound` in [models.go](internal/domain/models.go) and [storage.go](internal/storage/storage.go).
    * Updated `SQLiteStorage.DeleteMemory` in [sqlite.go](internal/storage/sqlite.go) to inspect `res.RowsAffected()` and return `ErrMemoryNotFound` when zero rows are matched or deleted.
    * Refactored `MemoryDeleteTool` in [memory.go](internal/tools/memory.go) to intercept `ErrMemoryNotFound` and return descriptive error feedback with zero-records-deleted telemetry and fuzzy key suggestions (`Did you mean: <matches>?`) or cross-scope hints (`exists in scope "global"`), preventing silent no-op failures and context desynchronization when a model issues an inexact memory deletion impulse.
* **Memory Confidence Adapter Mapping & Recall Visibility**:
    * Extracted `toToolMemoryItem()` in [memory_adapter.go](internal/engine/memory_adapter.go) to unify struct conversions between `storage.Memory` and `tools.MemoryItem`.
    * Fixed bug in `DiagnoseMemories()` where `Confidence` (and other attributes) was dropped during struct mapping for `MostAccessed` and `StaleCandidates`, causing the model to observe `confidence: 0` when inspecting memories.
    * Surfaced `conf: %.2f` scores in `MemoryRecallTool` output in [memory.go](internal/tools/memory.go) and added integer fallback parsing for `confidence` parameter input.
* **Encrypted Memory Content Search & Robust FTS Query Fallback**:
    * Resolved issue where memory searches failed to match text within `content` in encrypted vaults (e.g., searching for `xcodebuild` when key is `arch:something:other` and tags are `["build", "ios"]`).
    * In encrypted vaults (`encryptionKey != ""`), `content` is stored as AES-GCM ciphertext (`enc:v1:...`) in SQLite and virtual tables (`memories_fts`) to preserve zero-knowledge security invariants, preventing native SQLite FTS / LIKE matching on encrypted columns.
    * Enhanced `QueryMemories` and `queryMemoriesFallbackLike` in [sqlite.go](internal/storage/sqlite.go) to query candidate records by scope/category/session in SQL and perform post-decryption matching against `mem.Content`, `mem.Key`, and `mem.Tags` in Go memory, respecting search limits and access telemetry.
    * Broadened FTS query error recovery in `QueryMemories` to fall back to LIKE matching and in-memory evaluation for all query syntax/tokenization failures (such as colons in `arch:something`), eliminating `no such column` failures when colons or operators are queried.
    * Added regression test coverage in `TestSQLiteStorage_EncryptedMemories_FTS` and `TestSQLiteStorage_FTS_ColonFallback` in [storage_test.go](internal/storage/storage_test.go).

## 2026-10-09

* **Memory Auditing Diagnostics & Ranking Inversion Fix**:
    * Fixed ranking inversion bug in `DiagnoseMemories()` in [sqlite.go](internal/storage/sqlite.go) where `MostAccessed` was delegating to `QueryMemories()` (which hardcoded `ORDER BY updated_at DESC LIMIT 5`), incorrectly surfacing recently edited memories instead of the highest-hit records.
    * Fixed stale candidate blindness in `DiagnoseMemories()` where `StaleCandidates` was filtering only within the 5 newest records returned by `QueryMemories()`, completely ignoring genuinely stale memories outside the top 5 by recency.
    * Updated `DiagnoseMemories()` with direct, optimized SQL queries:
        * `MostAccessed` orders strictly by `access_count DESC, updated_at DESC LIMIT 5`.
        * `StaleCandidates` queries `(access_count <= 1 OR updated_at < ?) ORDER BY access_count ASC, updated_at ASC LIMIT 10`.
    * Unified duplicate row-scanning and decryption code in [sqlite.go](internal/storage/sqlite.go) via a DRY `scanMemory(scanner scannable)` helper across `GetMemory()`, `QueryMemories()`, `queryMemoriesFallbackLike()`, and `DiagnoseMemories()`.
    * Enhanced `TestSQLiteStorage_MemoriesDiagnostics` in [storage_test.go](internal/storage/storage_test.go) to assert strict access count sorting, stale candidate detection, and scope confinement.
* **Subagent Worktree Isolation Safety Guard & Smart Defaulting**:
    * Resolved hazard where a parent agent invoking `spawn_subagent(isolate_worktree: false)` with an omitted `tool_preset` inadvertently inherited `tool_preset: "full"`, executing modifying tools (`write_file`, `replace_file_content`, `run_command`) directly in the user's primary checkout without branch protection or diff tracking.
    * Implemented smart defaulting in `SpawnSubagentTool` in [delegate.go](internal/tools/delegate.go): omitting `tool_preset` while specifying `isolate_worktree: false` automatically defaults to `tool_preset: "read_only"`.
    * Enforced explicit sensory contract validation across [delegate.go](internal/tools/delegate.go) and [delegate.go](internal/engine/delegate.go): explicitly requesting mutating tools (`tool_preset: "full"`) alongside `isolate_worktree: false` is rejected with an actionable error prompting the model to enable worktree isolation or switch to `read_only`.
    * Added regression test coverage in [delegate_test.go](internal/tools/delegate_test.go) and [delegate_test.go](internal/engine/delegate_test.go).
* **Subagent Session Resolution & Result Propagation**:
    * Added `SessionID` to `SubagentResult` in [internal/tools/delegate.go](internal/tools/delegate.go) and [internal/engine/delegate.go](internal/engine/delegate.go). When `spawn_subagent` concludes, parent models receive the explicit `session_id` (`sub_<short-uuid>`) in the tool observation, eliminating reliance on human-assigned session labels.
    * Implemented `resolveCanonicalSession` in [internal/engine/delegate.go](internal/engine/delegate.go) to map session labels, `subsession/<id>` branches, and canonical session IDs seamlessly across in-memory tracking, SQLite `sessions`, and node metadata hierarchies with automatic graph reloading (`Sync()`).
    * Enhanced `InspectSubagent` and `ReconcileSubagent` in [internal/engine/delegate.go](internal/engine/delegate.go) to accept either session IDs or session labels interchangeably, preventing `0 steps recorded` false reports and reconciling the true worktree branches rather than creating phantom branches.
    * Expanded test coverage in [internal/engine/delegate_test.go](internal/engine/delegate_test.go) verifying forensic inspection and branch reconciliation by session label.

## 2026-10-11

* **Repository Topology & Wakeup Documentation Alignment (`v0.3.1`)**:
    * **Root Orientation & Bootstrap ([GEMINI.md](GEMINI.md), [index.md](index.md))**: Updated the agent wakeup anchor and root index to reflect the completed `v0.3.1` architecture (`ADR-001` through `ADR-022`), the Four-Tier Package Stratification ([ADR-018](decisions/018-package-stratification-and-domain-decoupling.md)), the Three-Tier Memory Model (`L1: ContextShaper`, `L2: SmartReceipt & observation_blobs`, `L3: Cybernetic Memories`), and native subagent delegation (`spawn_subagent`, `inspect_subagent`, `reconcile_subagent`).
    * **Package Sub-Indices Synchronization**: Synchronized all 11 package `index.md` files ([cmd/please/index.md](cmd/please/index.md), [internal/domain/index.md](internal/domain/index.md), [internal/acp/index.md](internal/acp/index.md), [internal/config/index.md](internal/config/index.md), [internal/graph/index.md](internal/graph/index.md), [internal/worktree/index.md](internal/worktree/index.md), [internal/storage/index.md](internal/storage/index.md), [internal/providers/index.md](internal/providers/index.md), [internal/tools/index.md](internal/tools/index.md), [internal/engine/index.md](internal/engine/index.md), [internal/server/index.md](internal/server/index.md), and [internal/tui/index.md](internal/tui/index.md)) with the exact Go files on disk, removing stale references (`tools_handlers.go`, `options.go`) and documenting the `ViewStack` layers ([ADR-017](decisions/017-tui-viewstack-and-hierarchical-focus-architecture.md)), `shaper.go`, `receipt.go`, `delegate.go`, and `memory.go`.
    * **Context Shaping & README Overhaul ([docs/context_resonance.md](docs/context_resonance.md), [README.md](README.md))**: Replaced legacy wall-clock decay documentation with `ContextShaper` (`SigmoidShaper`, `WindowShaper`, `ResonanceShaper`), Monotonic Prefix Invariance ([ADR-020](decisions/020-cache-stable-context-shaping-and-pure-prompt-projections.md)), and `SmartReceipt` virtual paging ([ADR-021](decisions/021-tiered-sensory-storage-and-observation-compaction.md)). Updated `README.md` with `please init`, `please acp`, `please vault`, complete TUI slash commands, Living Scenarios testing, and the 4-tier package map.

## 2026-10-13

* **Tool Parameter Coercion Hardening & Marshaling Resilience**:
    * Hardened `getIntArg`, `getBoolArg`, and added `getFloatArg` in [sandbox.go](internal/tools/sandbox.go) with whitespace trimming and float-string support to protect against stringified JSON arguments (`"25"`, `"true"`, `"false"`, `"0.95"`).
    * Replaced fragile manual type assertions in `SpawnSubagentTool` and `ReconcileSubagentTool` in [delegate.go](internal/tools/delegate.go) (`max_steps`, `isolate_worktree`, `cleanup_worktree`), resolving silent fallbacks to default values when models send stringified numbers or booleans.
    * Upgraded `InspectReceiptTool` in [receipt.go](internal/tools/receipt.go) (`start_line`, `line_count`) and `Memory*` tools in [memory.go](internal/tools/memory.go) (`confidence`, `limit`, `detailed`) to use unified argument coercion helpers.
    * Added comprehensive unit test coverage in [sandbox_test.go](internal/tools/sandbox_test.go), [delegate_test.go](internal/tools/delegate_test.go), and [receipt_test.go](internal/tools/receipt_test.go).

## 2026-10-14

* **Subagent Cognitive Schema Alignment (`step_budget`)**:
    * Re-anchored `SpawnSubagentTool` parameter definition in [delegate.go](internal/tools/delegate.go) from `max_steps` to `step_budget` with actionable guidance ("Increase to 20-25 for complex code forensics or multi-file audits") matching LLM planning vocabulary.
    * Supported backward-compatible aliases in `SpawnSubagentTool` (`step_budget`, `step_limit`, and legacy `max_steps`).
    * Surfaced `StepBudget` alongside `StepsUsed` in `SubagentResult` across [tools/delegate.go](internal/tools/delegate.go) and [engine/delegate.go](internal/engine/delegate.go) for transparent telemetry.
    * Added unit test coverage for `step_budget` and `step_limit` aliases in [delegate_test.go](internal/tools/delegate_test.go).
* **TUI Memory Card Double-Rendering & Width Alignment Fix**:
    * Fixed double rendering in [view.go](internal/tui/view.go) where `MemoryCardOverlay` caused `Model.View()` to append `renderMemoryCard` below `m.Viewport.View()`, which already contained the rendered card. This overflowed the terminal height and pushed the upper viewport off-screen.
    * Fixed Lipgloss style width vs. frame size calculations in [memories_view.go](internal/tui/memories_view.go): properly differentiated between outer block width (`availWidth - borderWidth`) and inner content area (`availWidth - frameWidth`), eliminating divider line wrapping, dangling single-word line breaks, and asymmetrical right-inset borders.
    * Fixed indentation preservation in `wrapText` in [utils.go](internal/tui/utils.go) so that indented lines (markdown lists and blockquotes) maintain indentation across wrapped lines without overflowing the line width budget.
    * Added and updated regression unit tests in [tui_test.go](internal/tui/tui_test.go) verifying single-instance card rendering, exact viewport border alignment, and non-wrapping horizontal dividers.

## 2026-10-16

* **Raw Wire Inference Provider & Gemma 4 Streaming Lexer (`ollama-raw`)**:
    * Implemented `RawWireProvider` in [internal/providers/raw_wire.go](internal/providers/raw_wire.go) communicating directly with Ollama's `POST /api/generate` (`"raw": true`), bypassing Jinja templates and giving `please` direct token-level control over prompt structure and state transitions.
    * Implemented `Gemma4Codec` and stateful `Gemma4StreamLexer` in [internal/providers/wire/gemma4.go](internal/providers/wire/gemma4.go) with directional control token parsing (`<|turn>`, `<turn|>`, `<|channel>thought`, `<channel|>`, `<|tool_call>`, `<tool_call|>`, `<|tool_response>`, `<tool_response|>`).
    * Aligned multi-step tool execution with Google's canonical `chat_template.jinja`: tool calls and tool responses execute within a single continuous `<|turn>model` turn, eliminating out-of-distribution turn transitions and ensuring strictly append-only KV-cache continuity across tool iterations.
    * Added reasoning effort modulation (`off`, `low`, `medium`, `high`) supporting `<|think|>` token injection and empty-thought prefill suppression.
    * Added comprehensive unit and living scenario tests in [gemma4_test.go](internal/providers/wire/gemma4_test.go), [raw_wire_test.go](internal/providers/raw_wire_test.go), and [raw_wire_scenario_test.go](internal/engine/raw_wire_scenario_test.go).
* **Context Projection Inversion & KV-Cache Stability**:
    * **System Block Reordering**: Reordered `<|turn>system` assembly across [shaper.go](internal/engine/shaper.go) and [gemma4.go](internal/providers/wire/gemma4.go) so static wire guidelines, tool declarations, workspace contracts, and `<RECALLED_MEMORIES>` form a shared KV-cache prefix across all `/persona` roots, placing the specific persona identity last for maximum recency salience.
    * **Leaf Telemetry Ordering & Pinning**: Inverted `FormatTelemetryEnvelope` in [telemetry.go](internal/engine/telemetry.go) so `<ADDITIONAL_METADATA>` precedes `<USER_REQUEST>`, ensuring the human request directly abuts generation. Added `DeriveAmbientTelemetryAt` pinned to `userNode.Timestamp` and tracked `activeUserIdx` across intra-turn tool hops in [shaper.go](internal/engine/shaper.go) to eliminate timestamp drift and KV-cache invalidation during multi-step tool loops.
    * **Multi-Tool Segment Unpacking**: Added `ToolCount` to `AssistantSegment` across [service.go](internal/engine/service.go), [harness.go](internal/engine/harness.go), [shaper.go](internal/engine/shaper.go), and [chat.go](internal/tui/chat.go) to guarantee 1:1 narration-to-tool alignment when a single model step dispatches multiple tool calls.
* **Architecture Decision Records (ADRs) Formalization ([decisions/index.md](decisions/index.md))**:
    * Authored [ADR-024: Raw Wire Inference, Directional Control Token Lexing, and Canonical Tool-Loop Streaming](decisions/024-raw-wire-inference-and-canonical-tool-loop-streaming.md) formalizing the client-side `RawWireProvider`, `WireCodec` interface, `Gemma4StreamLexer` with rehearsal protection, and continuous-turn tool loop grammar.
    * Authored [ADR-025: Cache-Stable Prompt Projections, System Prefix Sharing, and Temporal Pinning](decisions/025-cache-stable-prompt-projections-and-temporal-pinning.md) establishing system prompt inversion for KV-cache prefix sharing across personas, leaf telemetry inversion for user-attentional focus, temporal pinning (`DeriveAmbientTelemetryAt`) across intra-turn tool hops, and multi-tool segment unpacking.
    * Updated [GEMINI.md](GEMINI.md) and [index.md](index.md) navigation hubs to reference the expanded 25-ADR corpus and `v0.3.2` active baseline.

## 2026-11-16

* **`v0.3.3` & `v0.4.0` Engineering Audit Ledger ([docs/roadmap_v0.3.3.md](docs/roadmap_v0.3.3.md))**:
    * Recorded the complete repository audit across security perimeter boundaries, vault/L2 storage hygiene, CLI/ACP/Remote convergence seams, and `v0.4.0` strategic horizons, and linked the roadmap from [index.md](index.md) and [GEMINI.md](GEMINI.md).
* **ADR-023 Self-Hosting Isolation & Server Security Perimeter Hardening ([decisions/023-subprocess-recursion-guardrails-and-self-hosting-isolation.md](decisions/023-subprocess-recursion-guardrails-and-self-hosting-isolation.md))**:
    * **Configuration Quarantine & Symlink Walk Hardening**: Added `config.json` to `SensitivePathPatterns` in [sandbox.go](internal/tools/sandbox.go) and added `ValidateSafePath` checks on symlinked entries in `walkSensoryTree` ([sense.go](internal/tools/sense.go)), blocking `read_file`, `write_file`, `edit_file`, `grep_search`, and `list_files_recursive` from accessing configuration files or escaping symlink targets.
    * **Dispatch-Level `SandboxPolicy` Enforcement**: Implemented `IsToolAllowedForPolicy` and `DispatchWithPolicy` in [registry.go](internal/tools/registry.go), `Manager.ExecuteToolCallWithPolicy` in [service.go](internal/engine/service.go), and early dispatch enforcement in `SessionHarness.ExecuteTurn` ([harness.go](internal/engine/harness.go)) prior to `PermissionGate` prompting, defeating raw `<call>...</call>` policy bypasses.
    * **Subagent Capability Intersection & `PermissionGate` Inheritance**: Bounded `SubagentOrchestrator.SpawnSubagent` ([delegate.go](internal/engine/delegate.go)) strictly by `min(ParentPolicy, ToolPreset)` (excluding `execute_command` under `standard` parent policy and restricting `strict` parents to sensory tools) and propagated parent `PermissionGate` callbacks into `NewSubagentHarness` with child `sub_<id>` attribution.
    * **Cross-Process Recursion Sentinels (`PLEASE_HARNESS_DEPTH`)**: Injected `PLEASE_HARNESS_DEPTH` and `PLEASE_PARENT_SESSION` into sanitized subprocess environments in [exec.go](internal/tools/exec.go), enforced leaf-only execution and active parent playhead protection via `IsSubprocessRecursion()` in [harness.go](internal/engine/harness.go) and [main.go](cmd/please/main.go).
    * **Daemon `/api/image` Path Confinement & CORS Hardening**: Hardened `Server.handleImage` ([server.go](internal/server/server.go)) with `tools.ValidateSafePath` and strict image extension validation, and constrained `corsMiddleware` to trusted local/loopback origins (`localhost`, `127.0.0.1`, `::1`, `*.local`).
    * Promoted ADR-023 status from `Proposed` to `Accepted` and added comprehensive unit tests across `internal/tools`, `internal/engine`, and `internal/server`.

## 2026-11-17

* **Directory Visibility Alignment & `.please` Quarantine ([sandbox.go](internal/tools/sandbox.go), [sense.go](internal/tools/sense.go))**:
    * Added workspace-relative `.please` directory quarantine in `ValidateSafePath` so `list_directory(".please")` and direct `.please/*` file access are blocked while preserving out-of-tree worktree execution under `~/.please/worktrees/`.
    * Aligned `ListDirectoryTool` with `walkSensoryTree` (`list_files_recursive`) to filter out `.git`, `.please`, `SensitivePathPatterns`, and escaping/quarantined symlinks.
* **Phase 2 (`v0.3.3`): Vault Encryption Completeness & L2 Storage Hygiene**:
    * **Encrypted `observation_blobs` ([sqlite.go](internal/storage/sqlite.go), [vault.go](cmd/please/vault.go))**: Encrypted gzipped blob payloads with `EncryptField` / `DecryptField` when `encryption_key` is configured, and extended `please vault decrypt` (`decryptSQLiteVault`) to decrypt `observation_blobs`.
    * **Orphaned Blob Purge & Cold Observation Eviction ([sqlite.go](internal/storage/sqlite.go), [service.go](internal/engine/service.go))**: Purged orphaned `observation_blobs` inside `SQLiteStorage.GarbageCollect()` and evicted bulky raw `obs.Result` payloads to compact `SmartReceipt` strings at rest during `CompactRangeWithDirective`.
    * **Orphaned Subsession Cleanup ([worktree.go](internal/worktree/worktree.go), [vault.go](cmd/please/vault.go))**: Added `Manager.CleanOrphanedSubsessions` to prune stale `subsession/sub_*` worktrees and branches, wired into `please vault clean`.
    * Added unit tests in [sandbox_test.go](internal/tools/sandbox_test.go), [blob_test.go](internal/storage/blob_test.go), [vault_test.go](cmd/please/vault_test.go), and [worktree_test.go](internal/worktree/worktree_test.go).
* **Vault Decryption SQL Cursor Hygiene ([vault.go](cmd/please/vault.go))**: Checked `rows.Err()` and `Scan` errors across `nodeRows`, `memRows`, and `blobRows` loops in `decryptSQLiteVault` so mid-iteration SQLite errors abort before transaction commit.
* **Phase 3 (`v0.3.3`): Entrypoint, ACP, Remote & Raw-Wire Convergence**:
    * **Unified `Manager.ApplyConfig` ([service.go](internal/engine/service.go), [main.go](cmd/please/main.go), [acp.go](cmd/please/acp.go), [diagnostics.go](cmd/please/diagnostics.go), [model.go](internal/tui/model.go))**: Extracted canonical `Manager.ApplyConfig(cfg)` synchronizing steering flags, active `ContextShaper`, workspace root, and `NumCtx` uniformly across standalone TUI, `serve`, `acp`, diagnostics, and `tui.NewModel`.
    * **Diagnostic Scorecard Alignment ([shaper.go](internal/engine/shaper.go), [diagnostics.go](cmd/please/diagnostics.go), [diagnostics_test.go](cmd/please/diagnostics_test.go))**: Exposed `FidelityTier.String()`, `EvaluateNode`, and `Manager.EvaluateNodeFidelity` so `please inspect` renders scores and fidelity tiers from the active shaper (`sigmoid`, `window`, or `resonance`).
    * **One-Shot CLI Convergence ([main.go](cmd/please/main.go))**: Routed non-`--no-gen` one-shot CLI turns through `SessionHarness.ExecuteTurn` (respecting `IsSubprocessRecursion()` and `PermissionGate`).
    * **ACP Session Workspace Isolation ([agent.go](internal/acp/agent.go), [service.go](internal/engine/service.go), [graph.go](internal/graph/graph.go), [agent_test.go](internal/acp/agent_test.go))**: Isolated per-session ACP workspaces via `CloneWithWorkspace(sCwd, a.workspaceDir)` with custom tool preservation and `Graph.Replace` in-place sync invariance across cloned managers.
    * **`RemoteDaemonStorage` Parity ([server.go](internal/server/server.go), [remote.go](internal/storage/remote.go), [remote_test.go](internal/storage/remote_test.go), [server_test.go](internal/server/server_test.go))**: Aligned `/api/v1/gc` (`purged_records`) and implemented `MemoryStore` (`/api/v1/memories`, `/api/v1/memories/diagnose`) and `ObservationStore` (`/api/v1/observations`, `/api/v1/observations/{receipt_id}`) over REST.
    * **`RawWireProvider` Multimodal Images ([raw_wire.go](internal/providers/raw_wire.go), [raw_wire_test.go](internal/providers/raw_wire_test.go))**: Added base64 `Images` payload encoding to `ollamaRawGenerateRequest` for `ollama-raw`.
* **Static Analysis & Documentation Sync**:
    * Added `rows.Err()` error checking in `SQLiteStorage.DiagnoseMemories` ([sqlite.go](internal/storage/sqlite.go)) and resolved all `gopls check` diagnostics (`strings.Builder` allocations and `strings.TrimPrefix` across [delegate.go](internal/engine/delegate.go), [gemma4.go](internal/providers/wire/gemma4.go), [memories_view.go](internal/tui/memories_view.go), and [confirm_overlay.go](internal/tui/confirm_overlay.go)).
    * Synchronized [daemon_protocol_spec.md](docs/daemon_protocol_spec.md), [roadmap_v0.3.3.md](docs/roadmap_v0.3.3.md), [GEMINI.md](GEMINI.md), [index.md](index.md), [README.md](README.md), and package `index.md` files (`server`, `storage`, `tools`, `engine`, `graph`, `worktree`, `providers`) with the `v0.3.3` implementation.

## 2026-11-20

* **Initialized `v0.4.0` Two-Track Roadmap ([docs/roadmap_v0.4.0.md](docs/roadmap_v0.4.0.md))**:
    * Branched `kbartley/v0.4.0-roadmap` from `v0.3.3` (`main`) and partitioned upcoming work into **Track A (Maintenance)**: `internal/tui/commands.go` decomposition, zero-build embedded web inspector hygiene (`internal/server/assets/index.html`, reserving rich web SPAs for a sibling workspace), safe Go module/`1.27` updates, and isolated `coder/acp-go-sdk v0.20.0` migration; and **Track B (Features)**: Sensory Organ & inference-time orientation (Candidate ADR-026), parallel subagent fan-out, and additional `WireCodec`s.
    * Linked [docs/roadmap_v0.4.0.md](docs/roadmap_v0.4.0.md) in [GEMINI.md](GEMINI.md) and [index.md](index.md).

## 2026-12-26 (`v0.3.4`)

* **Completed `v0.4.0` Maintenance Track (`M1`–`M4`)**:
    * **M1**: Decomposed `internal/tui/commands.go` into cohesive domain modules (`commands_config.go`, `commands_session.go`, `commands_memory.go`, `commands_worktree.go`).
    * **M2**: Polished the zero-build embedded web inspector (`internal/server/assets/index.html`) with SSE live refresh, session heads, and `SmartReceipt` metadata.
    * **M3**: Upgraded to Go 1.27, adopted stdlib `uuid`, added `goroutineleak` checks with `Close()` on `SQLiteStorage`/`Manager`, and modernized CI workflows.
    * **M4**: Migrated `coder/acp-go-sdk` to `v0.20.0` with compile-time interface assertions.
* **Model-Facing Ergonomics, Shape Tests & Turn Provenance (`43fc0c3`)**:
    * Added in-process policy-aware capability projection (`help` sensory tool + `please help`/`capabilities`) in [capabilities.go](internal/tools/capabilities.go) and [diagnostics.go](cmd/please/diagnostics.go) without allow-listing `please` as a subprocess.
    * Added structured `RejectionError`/`RejectionEnvelope` in [rejection.go](internal/tools/rejection.go), wired across tool dispatch, sandbox, exec, loop circuit breaker, and consent denials, plus relational shape tests in [ergonomics_shape_test.go](internal/tools/ergonomics_shape_test.go) and [shaper_shape_test.go](internal/engine/shaper_shape_test.go).
    * Added `TurnProvenance` stamping (`harness_version`, `git_sha`, sampler settings, `system_prefix_hash`, `prompt_hash`, `step_prefix_hashes`, `intra_turn_kv_reuse`) in [provenance.go](internal/engine/provenance.go) and `please vault export` JSONL escape hatch in [vault.go](cmd/please/vault.go).
* **Graduated Layer 0 `internal/lang` ([ADR-026](decisions/026-sexp-policy-language-graduation.md)) & `please eval` (`3cbb0dd`, `1f50f27`, `8900ca6`, `7a24b81`)**:
    * Graduated the zero-dependency S-expression core from `please-ship/internal/sexp` into Layer 0 [internal/lang](internal/lang/index.md).
    * Hardened with short-circuiting `and`/`or`, core predicates/string builtins (`not`, `null?`, `string-append`, `string-prefix?`, `string-contains?`, `apply`), `EvalError.Frames`/`FormatStack`, canonical SHA-256 `Hash`, `EvalBudget`/context cancellation, race-safe `Env.Seal`/`Fork`, and finite IEEE-754 `Float` with `-0.0` normalization and round-trip `Format`/`Hash`.
    * Added `please eval` CLI subcommand ([eval.go](cmd/please/eval.go)) supporting inline expressions, `-f <file>`, stdin, `--hash`, `--pretty`, `--json`, and budget flags.

## 2026-12-30

* **Execution Ergonomics & Shell Security (`6527d01`, `bfdf4eb`, `3c9e68f`, `6869e0c`)**:
    * Surfaced stderr to models on failed commands, added workspace-confined `cwd` parameter on `execute_command`, tiered command timeouts (`DefaultCommandTimeout` 30s / `SlowCommandTimeout` 180s), and added `blood` to `DefaultAllowedCommands` and `CommandTimeoutTiers`.
    * Replaced naive separator splitting with quote-aware `parsePipelineSegments` in [exec.go](internal/tools/exec.go), added safe inline `VAR=val` prefixes with `ENV_VAR_PROHIBITED` blocking privileged/hook overrides, and added targeted 1-hop refusal hints for `rm`/`rmdir`, `sed`/`awk`, `xargs`, `env`, and blocked interpreters/shells.
* **Interactive `/config` Modal Screen & Viewport Wrapping Fix (`5e1915a`)**:
    * Added `ConfigLayer` and `ConfigEditOverlay` ([config_layer.go](internal/tui/config_layer.go)) with Arrow/Vim navigation, grouped sections, origin badges, redacted secret display, and modal editing; extracted `applyConfigField` and retired individual `/config <subcmd>` commands and `/help` entries.
    * Fixed Bubble Tea chat viewport soft-wrap overflow and stale height calculation via cell-width-aware `wrapText` ([utils.go](internal/tui/utils.go)), wrapped tool/image rows ([chat.go](internal/tui/chat.go)), and dynamic `syncViewportDimensions()` ([view.go](internal/tui/view.go)).
* **`.please/policy.sexp` Predicates & Option A Evaporating Runway Wrap-Up (`222928a`)**:
    * Added optional quarantined `.please/policy.sexp` predicate engine ([policy.go](internal/tools/policy.go)) layered strictly above the Go security floor, surfacing `policy_hash` in `CapabilityMap` and `TurnProvenance`.
    * Replaced silent `toolSpecs = nil` capping in [harness.go](internal/engine/harness.go) with Option A evaporating runway bumpers (Yellow warning, Red final-step notice keeping `toolSpecs` intact), hard `RUNWAY_EXHAUSTED` guard, guaranteed 1-shot forced-synthesis recovery pass, and `runway_capped` provenance stamping.
* **OKF & ADR Bookkeeping Sweep**:
    * Added [ADR-027](decisions/027-model-ergonomics-provenance-and-runway-wrapup.md) and [ADR-028](decisions/028-programmable-sexp-tool-policy-predicates.md) and registered both in [decisions/index.md](decisions/index.md).
    * Synchronized [GEMINI.md](GEMINI.md), [index.md](index.md), [README.md](README.md), and package indices (`lang`, `tools`, `engine`, `tui`, `cmd/please`) with `main` through `6869e0c`.

## 2026-12-31

* **Drafted Proposed [ADR-029](decisions/029-network-egress-isolation-and-governed-egress-channels.md)**:
    * Captured the offline-by-default OS-enforced subprocess boundary, legible network cosmology in `CapabilityMap`/refusal hints, anti-laundering provenance tagging for external content, egress runway budgets, and optional governed `net_fetch` / `CONNECT`-passthrough proxy invariants (`no proxy without an OS wall`, `no TLS MITM`).
    * Folded in converged review consensus: dedicated **`CategoryNet`** tool taxonomy for `net_fetch` and mandatory process-local **`127.0.0.1` loopback** inside Phase 2 OS containment profiles; kept macOS containment (`sandbox-exec` vs. `pf`) and memory-laundering mechanics (explicit `{source, url}` provenance vs. `external_ref` auto-downgrade) open for further review.
    * Registered ADR-029 in [decisions/index.md](decisions/index.md) as `Proposed` (no Go changes yet).
* **Added Companion Chronicle ([The Governance of the Aether Tides](story/chronicles/the_governance_of_the_aether_tides.md))**:
    * Authored via local-model review session (George / `gemma4:26b-mlx`) translating ADR-029 into the `story/` codex and registered it in [story/chronicles/index.md](story/chronicles/index.md).




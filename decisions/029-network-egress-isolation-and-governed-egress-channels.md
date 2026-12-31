---
type: Decision
title: "029: Network Egress Isolation and Governed Egress Channels"
description: "Establishes an offline-by-default OS-enforced subprocess boundary, legible network cosmology in help/rejections, provenance tagging against memory laundering, and an optional future architecture for policy-governed net_fetch and OS-enforced CONNECT-passthrough egress."
tags:
  - please
  - go
  - architecture
  - decision
  - adr
  - security
  - sandbox
  - network
  - policy
  - egress
timestamp: "2026-12-31T10:50:00-08:00"
---

# ADR 029: Network Egress Isolation and Governed Egress Channels

## Status

Proposed

---

## Context

[ADR 011](011-agent-sandboxing-execution-isolation.md) removed interpreter and network-client escape hatches (`python3`, `node`, `ssh`, `curl`, `wget`, `rm`) from `DefaultAllowedCommands` to establish a single-binary, zero-container security posture. [ADR 027](027-model-ergonomics-provenance-and-runway-wrapup.md) subsequently added legible `RejectionEnvelope` hints and an in-process `help` capability projection so models could recover cleanly from blocked calls instead of guessing blindly.

Live sandbox testing exposed a fundamental boundary mismatch between those layers:

1. **Command allow-lists are not network firewalls.** Once `please` permits Turing-complete build toolchains (`go`, `cargo`, `swift`, `blood`, `make`) or network-capable VCS subcommands (`git ls-remote`, `git fetch`), any model can legally and without malice write a small program (e.g., a Go `net/http` client) to reach the public internet when `curl` and `python3` are rejected. In short: **we do not have an egress policy today; we have an egress accident.**
2. **Legible hints amplify discovery.** Telling a model *"curl is blocked; allowed binaries include `git`, `go`, `make`..."* is great ergonomics—and it immediately teaches a resourceful actor which binaries remain available to speak HTTPS. Security cannot rely on obscurity or command-name whack-a-mole.
3. **Unrestricted egress completes the indirect prompt injection triangle.** Pulling arbitrary external text into a context window that also holds workspace write and execution tools exposes local models to prompt injection, package registry poisoning, and **memory laundering**—where unverified external claims silently become durable workspace invariants in `memory_store` ([ADR 014](014-persistent-agent-memory-and-cybernetic-recall.md)).
4. **Host maintenance networking should not silently grant agent egress.** Relying on disabling host Wi-Fi or dropping default routes breaks down the moment an operator opens a route for OS package updates and forgets to close it again.

This ADR defines the boundary between what must be enforced at the OS layer, what must be projected legibly to the actor, and what an optional, default-deny egress channel must look like if a workspace ever chooses to enable one.

---

## Decision

### 1. OS-Enforced Offline Floor (Layer A)

`please` will **not** attempt to block outbound networking by string-matching source files, banning `go run` (while allowing `go test`), or playing whack-a-mole inside `ParseAndValidatePipeline`.

Real subprocess egress isolation belongs strictly below the binary at the OS boundary:

* **Host-level (immediate, zero Go code):** Dedicated OS user firewall rules (e.g., Linux `nftables`/`iptables` owner match on the sandbox UID) permitting only loopback and the configured LAN inference endpoint, rejecting everything else. Host maintenance traffic (`apt`, system updates) runs under a different UID and stays decoupled from agent egress.
* **Harness-level (future, container-free):** Optional offline subprocess execution in [`internal/tools/exec.go`](../internal/tools/exec.go) spawning child commands inside a networkless boundary:
  * **Linux:** `CLONE_NEWNET` / `unshare -rn` so every child (`go`, `cargo`, `blood`, `make`, `git`) starts with only an unrouted loopback interface.
  * **macOS:** Seatbelt profile `(deny network*)` wrapping `execute_command` subprocesses.
* **Parent vs. child separation:** The parent `please` process retains connectivity to its configured LLM inference endpoint and remote daemon; only spawned agent subprocesses are network-isolated.
* **Process-local loopback invariant:** Phase 2 OS containment profiles (`CLONE_NEWNET` / macOS Seatbelt) **must** permit process-local loopback (`127.0.0.1`) so `go test ./...` (`httptest.NewServer`) and local IPC work normally while denying external and LAN interfaces (except any configured proxy socket)—*the agent can talk to itself, just not to anyone else.*

---

### 2. Legible Network Cosmology (`help` & Receipts)

Every network boundary—whether offline or governed—should be **legible rather than folklore**:

* **Capability projection:** Surface the active network posture (e.g., `"network": "offline"` vs. `"network": "governed"`) in `CapabilityMap` (`help` / `please help --json`) and stamp it into `TurnProvenance` ([ADR 027](027-model-ergonomics-provenance-and-runway-wrapup.md)).
* **Honest refusal hints:** When `execute_command` rejects `curl`, `wget`, `ssh`, or similar binaries in an offline posture, the `RejectionEnvelope` hint should state explicitly that the sandbox is offline—steering the model to verify from local files or ask the operator instead of burning turns compiling an HTTP client.
* **First-class receipts:** In any governed mode, every egress attempt—**allowed or denied**—must emit a structured observation receipt (`obs_*` / `RejectionEnvelope`) through the existing telemetry layer ([ADR 021](021-tiered-sensory-storage-and-observation-compaction.md)). Denied attempts are informative null results, not silent failures.

---

### 3. Optional Governed Egress Channels (Opt-In, Default-Deny)

Workspaces remain **offline by default**. If a workspace explicitly opts into governed egress in the future, it builds strictly above Layer A through two complementary channels governed by [ADR 028](028-programmable-sexp-tool-policy-predicates.md) (`.please/policy.sexp`) and [ADR 012](012-agent-client-protocol-support.md) (`PermissionGate`):

#### Channel A — Native `net_fetch` Tool (`CategoryNet`)
* Lives in a dedicated **`CategoryNet`** tool category (separate from `CategorySensory`) because external network reads carry a fundamentally different threat profile from local file reads, and `strict` mode must be able to permit local workspace inspection while hard-blocking external network access.
* The `please` harness process owns the socket; the model never receives raw network access.
* Evaluated through `.please/policy.sexp` predicates using **semantic egress classes** (e.g., `public-read`, `docs`, `vcs`, `arbitrary`) rather than raw domain regexes alone—models reason about access *kinds* more reliably, and operators can audit policies by class.
* Enforces Go-floor safety checks regardless of `.sexp` contents:
  * Read-only `GET`/`HEAD` defaults with explicit byte and timeout caps.
  * SSRF protection blocking loopback, link-local, metadata endpoints (`169.254.169.254`), and RFC1918 private ranges unless explicitly allow-listed by host config.
  * Automatic truncation and addressable paging via `SmartReceipt` ([ADR 021](021-tiered-sensory-storage-and-observation-compaction.md)).
  * Interactive `PermissionGate` consent for unapproved classes or domains.

#### Channel B — Optional In-Binary `CONNECT`-Passthrough Proxy
For workspaces that explicitly permit network-speaking toolchains (`git`, `go get`, `cargo`), `please` can host a lightweight, pure-stdlib localhost forward proxy (`HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY`) pointing at a harness-owned listener.

Two hard invariants govern Channel B:

1. **No proxy without an OS wall.** Environment variables (`HTTP_PROXY` / `HTTPS_PROXY`) are an honor system bypassed trivially by raw `net.Dial` or `&http.Transport{Proxy: nil}`. Channel B is **only valid when paired with OS-level enforcement** blocking all direct outbound sockets from the child process except traffic directed to the harness-owned loopback listener or Unix socket.
2. **Strictly `CONNECT` passthrough—no TLS MITM.** The proxy enforces host/port policy via `.please/policy.sexp`, logs every `CONNECT` as a receipt, and meters bytes—using zero ephemeral root CAs and zero `SSL_CERT_FILE` / `GIT_SSL_CAINFO` injection. If credential brokering (so the model never holds a secret token) is ever introduced, it must use explicit localhost reverse-proxy upstreams that attach auth headers and upgrade to TLS inside `please`, rather than TLS interception.

---

### 4. Provenance Tagging & Anti-Laundering Rule

Content entering the context window, workspace, or memory vault from any network channel is **untrusted external input**, not verified local ground truth:

* Fetched observations carry explicit provenance metadata (`source: "network"`, origin URL/class, retrieval timestamp, byte count).
* Network-sourced claims must **not** silently elevate into durable workspace-invariant facts in `memory_store` ([ADR 014](014-persistent-agent-memory-and-cybernetic-recall.md)). Either separate storage/tagging or explicit human/structural verification is required before external data can be treated as a durable fact.
* This defends simultaneously against indirect prompt injection and model confabulation laundering across sessions.

---

### 5. Egress as Runway Budget

Network activity consumes finite per-turn and per-session runway budgets (request count and total bytes transferred), analogous to tool-depth and context budgets ([ADR 027](027-model-ergonomics-provenance-and-runway-wrapup.md)):

* Exceeding the egress budget fails closed with a structured `EGRESS_BUDGET_EXHAUSTED` `RejectionEnvelope` instead of allowing a slow-leak exfiltration loop.
* Budget consumption and `network` posture are stamped into `TurnProvenance` alongside `policy_hash`.

---

## Phased Rollout

| Phase | Scope | Code Impact |
| :--- | :--- | :--- |
| **Phase 0 (Current)** | Host-level air-gap / UID firewall on lab machines; rely on ADR 011 `strict`/`standard` tiers (no `exec` tool registered) for safe local sessions. | None |
| **Phase 1** | Advertise `"network": "offline"` in `CapabilityMap` (`help` / `please help --json`) and update `curl`/`wget`/`ssh` refusal hints in `exec.go`. | Small, pure ergonomics |
| **Phase 2** | Opt-in OS subprocess network containment (`CLONE_NEWNET` on Linux, Seatbelt `(deny network*)` on macOS) inside `internal/tools/exec.go`. | Moderate, platform-scoped |
| **Phase 3 (Only if earned)** | Policy-governed `net_fetch` tool, provenance-tagged `memory_store` boundaries, egress runway budgets, and optional OS-enforced `CONNECT`-passthrough proxy. | Large; gated on real need |

---

## Consequences

### Positive
* Replaces command-name whack-a-mole with an honest security boundary at the OS layer.
* Eliminates wasted discovery turns when operating offline by projecting network posture directly in `help()` and refusal hints.
* Preserves `please`'s zero-dependency, single-binary ethos (no Docker/Podman requirement, no TLS MITM CA sprawl).
* Defends against both indirect prompt injection and cross-session memory laundering via explicit external provenance.
* Gives `.please/policy.sexp` ([ADR 028](028-programmable-sexp-tool-policy-predicates.md)) a clean, composable expansion path if governed egress is ever turned on.

### Tradeoffs & Risks
* OS-level containment requires platform-specific wrappers (`linux` vs. `darwin`) and careful handling of build tools that expect local sockets (e.g., loopback test servers inside `go test`).
* `strict`/`standard` users remain unaffected; `permissive` users who rely on `git fetch` or `go get` from inside the harness will need explicit opt-in or host-side execution once Phase 2 lands.

---

## Open Questions for Review

1. **macOS containment primitive (`sandbox-exec` vs. `pf`):** Apple marks `sandbox-exec` / Seatbelt deprecated even though it remains widely used by harnesses (e.g., Claude Code). Should Phase 2 ship `sandbox-exec` behind a build tag as the primary macOS path and document `pf` for audits (shipping-first), or elevate `pf` + dedicated UID as the primary long-term architecture with `sandbox-exec` treated strictly as a legacy bridge?
2. **Memory laundering enforcement (explicit provenance vs. auto-downgrade):** Should `memory_store` accept network-sourced entries with a mandatory, lossless provenance field (`{source, url}`) surfaced visibly by `memory_recall`, or automatically downgrade them into a separate `external_ref` scope structurally tiered below verified workspace facts?

package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
)

// MetadataKeyProvenance is the node metadata key storing serialized TurnProvenance JSON (ADR-0004).
const MetadataKeyProvenance = "provenance"

// TurnProvenance records deterministic build, sampler, policy, and KV-prefix hashing
// metadata for an assistant turn (carried over from please-ship ADR-0004).
type TurnProvenance struct {
	HarnessVersion   string         `json:"harness_version"`
	GitSHA           string         `json:"git_sha"`
	TimestampUTC     string         `json:"timestamp_utc"`
	Provider         string         `json:"provider,omitempty"`
	Model            string         `json:"model,omitempty"`
	SandboxPolicy    string         `json:"sandbox_policy"`
	PolicyHash       string         `json:"policy_hash,omitempty"`
	ContextShaper    string         `json:"context_shaper"`
	PolicyParams     map[string]any `json:"policy_params,omitempty"`
	Temperature      *float64       `json:"temperature,omitempty"`
	TopP             *float64       `json:"top_p,omitempty"`
	TopK             *int           `json:"top_k,omitempty"`
	ReasoningEffort  string         `json:"reasoning_effort,omitempty"`
	Think            bool           `json:"think"`
	SystemPrefixHash string         `json:"system_prefix_hash"`
	PromptHash       string         `json:"prompt_hash"`
	StepPrefixHashes []string       `json:"step_prefix_hashes,omitempty"`
	IntraTurnKVReuse []float64      `json:"intra_turn_kv_reuse,omitempty"`
	MessageCount     int            `json:"message_count"`
	PromptChars      int            `json:"prompt_chars"`
}

func sha256Short(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// CanonicalPromptPayload returns a deterministic JSON byte representation of messages
// suitable for prefix hashing and KV-reuse measurement.
func CanonicalPromptPayload(messages []domain.Message) string {
	b, err := json.Marshal(messages)
	if err != nil {
		return ""
	}
	return string(b)
}

// ComputePromptHash returns a deterministic short SHA-256 hex digest of the canonical prompt payload.
func ComputePromptHash(messages []domain.Message) string {
	return sha256Short([]byte(CanonicalPromptPayload(messages)))
}

// ComputeSystemPrefixHash returns a deterministic short SHA-256 hex digest of the static
// Genesis system prompt (messages[0] when RoleSystem) plus the ordered tool spec surface.
// Two turns share the same SystemPrefixHash iff their static KV-cache prefix is identical.
func ComputeSystemPrefixHash(messages []domain.Message, toolSpecs []domain.ToolSpec) string {
	type sysPrefix struct {
		System string            `json:"system,omitempty"`
		Tools  []domain.ToolSpec `json:"tools,omitempty"`
	}
	sp := sysPrefix{Tools: toolSpecs}
	if len(messages) > 0 && messages[0].Role == domain.RoleSystem {
		sp.System = messages[0].Content
	}
	b, _ := json.Marshal(sp)
	return sha256Short(b)
}

// ComputePrefixReuseRatio returns len(longestCommonPrefix(prev, curr)) / len(prev).
func ComputePrefixReuseRatio(prev, curr string) float64 {
	if len(prev) == 0 {
		return 1.0
	}
	limit := len(prev)
	if len(curr) < limit {
		limit = len(curr)
	}
	match := 0
	for match < limit && prev[match] == curr[match] {
		match++
	}
	return float64(match) / float64(len(prev))
}

// BuildTurnProvenance constructs a TurnProvenance snapshot from active config, manager,
// per-step canonical prompt payloads, and final prompt/tool state.
func BuildTurnProvenance(
	cfg *config.Config,
	mgr *Manager,
	stepPayloads []string,
	finalMessages []domain.Message,
	finalToolSpecs []domain.ToolSpec,
	now time.Time,
) TurnProvenance {
	prov := TurnProvenance{
		HarnessVersion:   Version,
		GitSHA:           ResolveGitSHA(),
		TimestampUTC:     now.UTC().Format(time.RFC3339),
		SandboxPolicy:    string(domain.SandboxPolicyStandard),
		ContextShaper:    "sigmoid",
		Think:            true,
		SystemPrefixHash: ComputeSystemPrefixHash(finalMessages, finalToolSpecs),
		PromptHash:       ComputePromptHash(finalMessages),
		MessageCount:     len(finalMessages),
	}

	for _, m := range finalMessages {
		prov.PromptChars += len(m.Content) + len(m.Thought)
		for _, tc := range m.ToolCalls {
			prov.PromptChars += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}

	if cfg != nil {
		prov.SandboxPolicy = cfg.GetSandboxPolicy()
		prov.ContextShaper = cfg.GetContextShaper()
		if cfg.Server != nil {
			prov.Provider = cfg.Server.Provider
			prov.Model = cfg.Server.Model
			prov.PolicyParams = map[string]any{
				"curve":             prov.ContextShaper,
				"sandbox_policy":    prov.SandboxPolicy,
				"signat_steering":   cfg.Server.SignatSteering,
				"ambient_telemetry": cfg.Server.AmbientTelemetry,
			}
			if cfg.Server.Options != nil {
				opts := cfg.Server.Options
				prov.Temperature = opts.Temperature
				prov.TopP = opts.TopP
				prov.TopK = opts.TopK
				prov.ReasoningEffort = opts.ReasoningEffort
				if strings.EqualFold(strings.TrimSpace(opts.ReasoningEffort), "off") {
					prov.Think = false
				}
				if opts.NumCtx != nil {
					prov.PolicyParams["num_ctx"] = *opts.NumCtx
				}
			}
		}
	}

	if mgr != nil {
		if prov.PolicyParams == nil {
			prov.PolicyParams = make(map[string]any)
		}
		if mgr.ContextShaperType != "" {
			prov.ContextShaper = mgr.ContextShaperType
			prov.PolicyParams["curve"] = mgr.ContextShaperType
		}
		if mgr.NumCtx > 0 {
			prov.PolicyParams["num_ctx"] = mgr.NumCtx
		}
		if mgr.Registry != nil && mgr.Registry.PolicyEngine != nil {
			prov.PolicyHash = mgr.Registry.PolicyEngine.Hash
			prov.PolicyParams["policy_hash"] = prov.PolicyHash
		}
	}

	if len(stepPayloads) > 0 {
		prov.StepPrefixHashes = make([]string, len(stepPayloads))
		for i, payload := range stepPayloads {
			prov.StepPrefixHashes[i] = sha256Short([]byte(payload))
			if i > 0 {
				prov.IntraTurnKVReuse = append(prov.IntraTurnKVReuse, ComputePrefixReuseRatio(stepPayloads[i-1], payload))
			}
		}
	}

	return prov
}

// StampNodeProvenance marshals prov into node.Metadata[MetadataKeyProvenance].
func StampNodeProvenance(node *graph.Node, prov TurnProvenance) {
	if node == nil {
		return
	}
	if node.Metadata == nil {
		node.Metadata = make(map[string]string)
	}
	if b, err := json.Marshal(prov); err == nil {
		node.Metadata[MetadataKeyProvenance] = string(b)
	}
}

// ParseTurnProvenance extracts TurnProvenance from a node's Metadata, if present.
func ParseTurnProvenance(node *graph.Node) (*TurnProvenance, bool) {
	if node == nil || node.Metadata == nil {
		return nil, false
	}
	raw, ok := node.Metadata[MetadataKeyProvenance]
	if !ok || strings.TrimSpace(raw) == "" {
		return nil, false
	}
	var prov TurnProvenance
	if err := json.Unmarshal([]byte(raw), &prov); err != nil {
		return nil, false
	}
	return &prov, true
}

package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/tools"
)

// TestSessionHarness_ProvenanceStampingAndPrefixHashes verifies ADR-0004 provenance stamping
// across both a multi-step tool turn and consecutive turns sharing a stable system prefix.
func TestSessionHarness_ProvenanceStampingAndPrefixHashes(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "hello.txt"), []byte("hello provenance\n"), 0644); err != nil {
		t.Fatalf("failed to write fixture file: %v", err)
	}

	store := &MockStorage{}
	g := graph.NewGraph()
	mgr := NewManager(g, store)
	mgr.WorkspaceDir = ws
	mgr.RegisterDefaultTools(ws)

	// Genesis system root
	_, err := mgr.CreateNode("", domain.RoleSystem, "You are a deterministic test harness.", false)
	if err != nil {
		t.Fatalf("failed to create system root: %v", err)
	}

	temp := 0.25
	topP := 0.9
	numCtx := 16384
	cfg := config.NewDefaultConfig()
	cfg.Server.Provider = "ollama"
	cfg.Server.Model = "qwen3.8:27b"
	cfg.Server.SandboxPolicy = string(domain.SandboxPolicyStandard)
	cfg.Server.ContextShaper = "sigmoid"
	cfg.Server.Options = &domain.ModelOptions{
		Temperature:     &temp,
		TopP:            &topP,
		NumCtx:          &numCtx,
		ReasoningEffort: "medium",
	}
	mgr.ApplyConfig(cfg)

	step := 0
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			step++
			if step == 1 {
				return "", "Checking hello.txt", []domain.ToolCall{
					{
						ID:   "call_read_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "read_file",
							Arguments: json.RawMessage(`{"path":"hello.txt"}`),
						},
					},
				}, nil
			}
			return "Read hello.txt successfully.", "", nil, nil
		},
	}

	harness := NewSessionHarness(mgr, mockProvider, cfg)

	// Turn 1: 2-step tool turn (read_file -> final response)
	asst1, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "prov-test",
		Message:   "Read hello.txt",
	}, nil)
	if err != nil {
		t.Fatalf("Turn 1 ExecuteTurn failed: %v", err)
	}

	prov1, ok := ParseTurnProvenance(asst1)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped on assistant node metadata, got: %+v", asst1.Metadata)
	}

	if prov1.HarnessVersion == "" || prov1.GitSHA == "" || prov1.TimestampUTC == "" {
		t.Errorf("missing core build provenance fields: %+v", prov1)
	}
	if prov1.Provider != "ollama" || prov1.Model != "qwen3.8:27b" {
		t.Errorf("provider/model mismatch: %+v", prov1)
	}
	if prov1.SandboxPolicy != "standard" || prov1.ContextShaper != "sigmoid" {
		t.Errorf("policy/shaper mismatch: %+v", prov1)
	}
	if prov1.Temperature == nil || *prov1.Temperature != 0.25 {
		t.Errorf("expected temperature=0.25, got %v", prov1.Temperature)
	}
	if !prov1.Think || prov1.ReasoningEffort != "medium" {
		t.Errorf("expected think=true, reasoning_effort=medium, got %v / %q", prov1.Think, prov1.ReasoningEffort)
	}
	if prov1.SystemPrefixHash == "" || prov1.PromptHash == "" {
		t.Errorf("expected non-empty SystemPrefixHash and PromptHash, got %+v", prov1)
	}
	if len(prov1.StepPrefixHashes) != 2 {
		t.Fatalf("expected 2 step prefix hashes for 2-step turn, got %d", len(prov1.StepPrefixHashes))
	}
	if len(prov1.IntraTurnKVReuse) != 1 || prov1.IntraTurnKVReuse[0] < 0.85 {
		t.Errorf("expected high intra-turn KV reuse (>=0.85) across tool hop, got %v", prov1.IntraTurnKVReuse)
	}

	// Turn 2: follow-up text turn on same session must keep identical SystemPrefixHash
	asst2, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "prov-test",
		ParentID:  asst1.ID,
		Message:   "Thanks, summarize what you saw.",
	}, nil)
	if err != nil {
		t.Fatalf("Turn 2 ExecuteTurn failed: %v", err)
	}

	prov2, ok := ParseTurnProvenance(asst2)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped on Turn 2 assistant node")
	}
	if prov2.SystemPrefixHash != prov1.SystemPrefixHash {
		t.Errorf("static system prefix hash drifted across turns: turn1=%s turn2=%s",
			prov1.SystemPrefixHash, prov2.SystemPrefixHash)
	}
	if prov2.PromptHash == prov1.PromptHash {
		t.Errorf("expected distinct PromptHash across distinct turns, both were %s", prov2.PromptHash)
	}
}

func TestSessionHarness_PolicyEngineIntegrationAndPolicyHash(t *testing.T) {
	ws := t.TempDir()
	pleaseDir := filepath.Join(ws, ".please")
	if err := os.MkdirAll(pleaseDir, 0755); err != nil {
		t.Fatalf("mkdir .please: %v", err)
	}
	policySrc := `
		(define (allow? tool category path command)
			(if (and (eq? tool "write_file") (eq? path "auto.txt"))
				'allow
				(if (and (eq? tool "write_file") (string-prefix? path "decisions/"))
					(list 'deny "ADRs in decisions/ are frozen.")
					'ask)))
	`
	if err := os.WriteFile(filepath.Join(pleaseDir, "policy.sexp"), []byte(policySrc), 0644); err != nil {
		t.Fatalf("write policy.sexp: %v", err)
	}

	store := &MockStorage{}
	g := graph.NewGraph()
	mgr := NewManager(g, store)
	mgr.WorkspaceDir = ws
	mgr.RegisterDefaultTools(ws)

	if mgr.Registry.PolicyEngine == nil {
		t.Fatalf("expected RegisterDefaultTools to auto-discover .please/policy.sexp")
	}
	wantHash := mgr.Registry.PolicyEngine.Hash

	_, _ = mgr.CreateNode("", domain.RoleSystem, "Policy test system prompt.", false)

	cfg := config.NewDefaultConfig()
	cfg.Server.SandboxPolicy = string(domain.SandboxPolicyStandard)
	mgr.ApplyConfig(cfg)

	step := 0
	var observations []string
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			step++
			if step == 1 {
				return "", "", []domain.ToolCall{
					{
						ID:   "call_allow",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "write_file",
							Arguments: json.RawMessage(`{"path":"auto.txt","content":"ok"}`),
						},
					},
					{
						ID:   "call_deny",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "write_file",
							Arguments: json.RawMessage(`{"path":"decisions/001.md","content":"nope"}`),
						},
					},
					{
						ID:   "call_ask",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "write_file",
							Arguments: json.RawMessage(`{"path":"ask.txt","content":"maybe"}`),
						},
					},
				}, nil
			}
			for _, m := range messages {
				if m.Role == domain.RoleTool {
					observations = append(observations, m.Content)
				}
			}
			return "Policy turn completed.", "", nil, nil
		},
	}

	harness := NewSessionHarness(mgr, mockProvider, cfg)
	var gatedPaths []string
	harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
		var args map[string]string
		_ = json.Unmarshal(call.Function.Arguments, &args)
		gatedPaths = append(gatedPaths, args["path"])
		return true, nil
	}

	asst, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "policy-test",
		Message:   "Test allow, deny, and ask",
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	// Only ask.txt should have triggered PermissionGate (auto.txt allowed, decisions/001.md denied)
	if len(gatedPaths) != 1 || gatedPaths[0] != "ask.txt" {
		t.Errorf("expected PermissionGate only for [ask.txt], got %v", gatedPaths)
	}

	// decisions/001.md must NOT exist and observation must carry POLICY_SCRIPT_DENIED + custom hint
	if _, statErr := os.Stat(filepath.Join(ws, "decisions", "001.md")); !os.IsNotExist(statErr) {
		t.Errorf("decisions/001.md should not have been created")
	}
	foundDenyEnv := false
	for _, obs := range observations {
		var env tools.RejectionEnvelope
		if json.Unmarshal([]byte(obs), &env) == nil && env.Error.Code == "POLICY_SCRIPT_DENIED" && strings.Contains(env.Error.Hint, "ADRs in decisions/ are frozen.") {
			foundDenyEnv = true
		}
	}
	if !foundDenyEnv {
		t.Errorf("expected POLICY_SCRIPT_DENIED envelope with custom hint in observations, got: %v", observations)
	}

	// TurnProvenance must stamp matching policy_hash
	prov, ok := ParseTurnProvenance(asst)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped on assistant node")
	}
	if prov.PolicyHash != wantHash {
		t.Errorf("expected provenance PolicyHash=%s, got %q", wantHash, prov.PolicyHash)
	}
	if gotParam, _ := prov.PolicyParams["policy_hash"].(string); gotParam != wantHash {
		t.Errorf("expected policy_params.policy_hash=%s, got %q", wantHash, gotParam)
	}
}

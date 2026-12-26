package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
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

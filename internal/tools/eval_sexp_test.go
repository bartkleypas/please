package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/lang"
)

func TestEvalSexpTool_InlineFileHashAndSecurity(t *testing.T) {
	ws := t.TempDir()
	policyPath := filepath.Join(ws, "policy_demo.sexp")
	policySrc := `
(define (allow? tool category path command)
  (cond
    ((string-prefix? path "internal/") (list 'deny "protected"))
    ((eq? category "sensory") 'allow)
    (else 'ask)))
`
	if err := os.WriteFile(policyPath, []byte(policySrc), 0644); err != nil {
		t.Fatalf("write policy_demo.sexp: %v", err)
	}

	// Quarantined file under .please/
	if err := os.MkdirAll(filepath.Join(ws, ".please"), 0755); err != nil {
		t.Fatalf("mkdir .please: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".please", "policy.sexp"), []byte(`(define (allow? a b c d) 'allow)`), 0644); err != nil {
		t.Fatalf("write .please/policy.sexp: %v", err)
	}

	tool := EvalSexpTool(ws)
	if tool.Category != domain.CategorySensory {
		t.Fatalf("expected CategorySensory, got %s", tool.Category)
	}
	ctx := context.Background()

	t.Run("inline_expr", func(t *testing.T) {
		out, err := tool.Function(ctx, map[string]interface{}{
			"expr": `(+ 1 2 3.5)`,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasPrefix(out, "6.5\n") {
			t.Errorf("expected result prefix '6.5\\n', got %q", out)
		}
	})

	t.Run("preload_file_and_invoke_predicate", func(t *testing.T) {
		out, err := tool.Function(ctx, map[string]interface{}{
			"file": "policy_demo.sexp",
			"expr": `(allow? "write_file" "mutate" "internal/eval.go" "")`,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasPrefix(out, `(deny "protected")`) {
			t.Errorf("expected deny list, got %q", out)
		}
	})

	t.Run("hash_only_skips_eval", func(t *testing.T) {
		fixturePath := filepath.Join(ws, "data_only.sexp")
		dataSrc := `(dag (meta (name "fixture")) (node (id "n1")))`
		if err := os.WriteFile(fixturePath, []byte(dataSrc), 0644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		parsed, err := lang.ParseOne(dataSrc)
		if err != nil {
			t.Fatalf("ParseOne: %v", err)
		}
		wantHash := lang.Hash(parsed)

		out, err := tool.Function(ctx, map[string]interface{}{
			"file":      "data_only.sexp",
			"hash_only": true,
		})
		if err != nil {
			t.Fatalf("hash_only returned error: %v", err)
		}
		if !strings.Contains(out, wantHash) {
			t.Errorf("expected output to contain %s, got %q", wantHash, out)
		}
	})

	t.Run("quarantined_file_blocked", func(t *testing.T) {
		_, err := tool.Function(ctx, map[string]interface{}{
			"file": ".please/policy.sexp",
		})
		if err == nil {
			t.Fatalf("expected quarantine rejection for .please/policy.sexp, got nil")
		}
	})

	t.Run("budget_enforced_with_stack", func(t *testing.T) {
		_, err := tool.Function(ctx, map[string]interface{}{
			"expr": `(define (spin n) (spin (+ n 1))) (spin 0)`,
		})
		if err == nil {
			t.Fatalf("expected budget error on infinite recursion, got nil")
		}
		if !strings.Contains(err.Error(), "stack:") {
			t.Errorf("expected call stack in error, got %v", err)
		}
	})

	t.Run("missing_inputs_returns_actionable_hint", func(t *testing.T) {
		_, err := tool.Function(ctx, map[string]interface{}{})
		if err == nil || !strings.Contains(err.Error(), "requires 'expr', 'file', or both") {
			t.Errorf("expected actionable hint error, got %v", err)
		}
	})

	t.Run("sexp_path_in_expr_suggests_file_param", func(t *testing.T) {
		_, err := tool.Function(ctx, map[string]interface{}{
			"expr": "examples/complex_math.sexp",
		})
		if err == nil || !strings.Contains(err.Error(), "pass workspace file paths via the 'file' parameter") {
			t.Errorf("expected file parameter hint, got %v", err)
		}
	})

	t.Run("capability_map_projects_optional_args", func(t *testing.T) {
		reg := NewToolRegistry()
		reg.RegisterDefaults(ws)
		capMap := BuildCapabilityMap(reg, string(domain.SandboxPolicyStandard), DefaultAllowedCommands, "sensory")
		var found *CapabilityTool
		for i := range capMap.Tools {
			if capMap.Tools[i].Name == "eval_sexp" {
				found = &capMap.Tools[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("eval_sexp missing from sensory capability map")
		}
		got := strings.Join(found.OptionalArgs, ",")
		if got != "expr,file,hash_only,pretty" {
			t.Errorf("eval_sexp OptionalArgs = %q, want %q", got, "expr,file,hash_only,pretty")
		}
	})
}

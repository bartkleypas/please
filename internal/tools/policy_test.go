package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bartkleypas/please/internal/domain"
)

func TestPolicyEngine_QuarantineAndCompileErrors(t *testing.T) {
	ws := t.TempDir()
	// policy.sexp must be quarantined from direct tool access (ADR 011/023)
	if _, err := ValidateSafePath(ws, ".please/policy.sexp"); err == nil {
		t.Fatalf("expected .please/policy.sexp to be quarantined")
	} else {
		var rej *RejectionError
		if !errors.As(err, &rej) || rej.Code != "PATH_QUARANTINED" {
			t.Errorf("expected PATH_QUARANTINED for policy.sexp, got: %v", err)
		}
	}

	// Missing allow? fails compilation
	if _, err := CompilePolicy(`(define (other x) x)`, "test.sexp"); err == nil {
		t.Errorf("expected error when policy does not define 'allow?'")
	}
	// Non-callable allow? fails compilation
	if _, err := CompilePolicy(`(define allow? "yes")`, "test.sexp"); err == nil {
		t.Errorf("expected error when 'allow?' is not callable")
	}
	// Empty policy fails compilation
	if _, err := CompilePolicy(`; just a comment`, "test.sexp"); err == nil {
		t.Errorf("expected error for empty policy")
	}
	// Absent workspace policy returns (nil, nil)
	pe, err := DiscoverWorkspacePolicy(ws)
	if err != nil || pe != nil {
		t.Errorf("expected (nil, nil) when no policy.sexp exists, got (%v, %v)", pe, err)
	}
}

func TestPolicyEngine_DecisionsFailClosedAndRaceSafe(t *testing.T) {
	src := `
		(define (allow? tool category path command)
			(if (eq? category "sensory")
				'allow
				(if (and (eq? tool "execute_command")
						 (or (string-prefix? command "go test")
							 (eq? command "git status")))
					'allow
					(if (and (eq? category "mutate")
							 (string-prefix? path "decisions/"))
						(list 'deny "ADRs in decisions/ are frozen for this session.")
						(if (eq? path "forbidden.txt")
							'deny
							'ask)))))
	`

	pe, err := CompilePolicy(src, "policy.sexp")
	if err != nil {
		t.Fatalf("CompilePolicy failed: %v", err)
	}
	if len(pe.Hash) != 64 {
		t.Fatalf("expected 64-char SHA-256 PolicyEngine.Hash, got %q", pe.Hash)
	}

	cases := []struct {
		name     string
		tool     string
		cat      domain.ToolCategory
		args     string
		wantDec  PolicyDecision
		wantHint string
	}{
		{"sensory_allow", "read_file", domain.CategorySensory, `{"path":"README.md"}`, DecisionAllow, ""},
		{"exec_go_test_allow", "execute_command", domain.CategoryExecute, `{"command":"go test ./..."}`, DecisionAllow, ""},
		{"exec_git_status_allow", "execute_command", domain.CategoryExecute, `{"command":"git status"}`, DecisionAllow, ""},
		{"exec_other_ask", "execute_command", domain.CategoryExecute, `{"command":"go build ./..."}`, DecisionAsk, ""},
		{"mutate_decisions_deny_hint", "edit_file", domain.CategoryMutate, `{"path":"decisions/026.md"}`, DecisionDeny, "ADRs in decisions/ are frozen for this session."},
		{"mutate_forbidden_deny", "write_file", domain.CategoryMutate, `{"path":"forbidden.txt"}`, DecisionDeny, ""},
		{"mutate_normal_ask", "write_file", domain.CategoryMutate, `{"path":"main.go"}`, DecisionAsk, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict, evalErr := pe.Evaluate(context.Background(), tc.tool, tc.cat, json.RawMessage(tc.args))
			if evalErr != nil {
				t.Fatalf("Evaluate unexpected error: %v", evalErr)
			}
			if verdict.Decision != tc.wantDec || verdict.Hint != tc.wantHint {
				t.Errorf("got %+v, want {Decision:%s Hint:%q}", verdict, tc.wantDec, tc.wantHint)
			}
		})
	}

	// Concurrent evaluation must be race-free via sealed env + Fork()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := pe.Evaluate(context.Background(), "edit_file", domain.CategoryMutate, json.RawMessage(`{"path":"decisions/001.md"}`)); err != nil || v.Decision != DecisionDeny {
				t.Errorf("concurrent eval mismatch: %+v, err=%v", v, err)
			}
		}()
	}
	wg.Wait()

	// Fail-closed: infinite loop hits EvalBudget and returns DecisionDeny
	loopPE, err := CompilePolicy(`(define (allow? t c p cmd) (allow? t c p cmd))`, "loop.sexp")
	if err != nil {
		t.Fatalf("CompilePolicy loop failed: %v", err)
	}
	verdict, err := loopPE.Evaluate(context.Background(), "read_file", domain.CategorySensory, nil)
	if err == nil || verdict.Decision != DecisionDeny || !strings.Contains(verdict.Hint, "failing closed") {
		t.Errorf("expected fail-closed DecisionDeny on infinite loop, got verdict=%+v err=%v", verdict, err)
	}

	// Fail-closed: invalid return value returns DecisionDeny
	badPE, err := CompilePolicy(`(define (allow? t c p cmd) "maybe")`, "bad.sexp")
	if err != nil {
		t.Fatalf("CompilePolicy bad failed: %v", err)
	}
	verdict, err = badPE.Evaluate(context.Background(), "read_file", domain.CategorySensory, nil)
	if err == nil || verdict.Decision != DecisionDeny || !strings.Contains(verdict.Hint, "invalid decision") {
		t.Errorf("expected fail-closed DecisionDeny on invalid return, got verdict=%+v err=%v", verdict, err)
	}
}

func TestPolicyEngine_CannotWeakenGoSecurityFloor(t *testing.T) {
	ws := t.TempDir()
	pleaseDir := filepath.Join(ws, ".please")
	if err := os.MkdirAll(pleaseDir, 0755); err != nil {
		t.Fatalf("mkdir .please: %v", err)
	}
	// Permissive policy that approves EVERYTHING must still be stopped by the Go floor.
	policyPath := filepath.Join(pleaseDir, "policy.sexp")
	if err := os.WriteFile(policyPath, []byte(`(define (allow? t c p cmd) 'allow)`), 0644); err != nil {
		t.Fatalf("write policy.sexp: %v", err)
	}

	pe, err := DiscoverWorkspacePolicy(ws)
	if err != nil || pe == nil {
		t.Fatalf("DiscoverWorkspacePolicy failed: pe=%v err=%v", pe, err)
	}

	reg := NewToolRegistry()
	reg.RegisterDefaults(ws)
	reg.SetPolicyEngine(pe)

	// 1. sudo is still prohibited
	if _, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyPermissive), "execute_command", json.RawMessage(`{"command":"sudo ls"}`)); err == nil {
		t.Errorf("expected Go floor to block sudo even when policy.sexp returns 'allow")
	}
	// 2. subprocess `please` is still prohibited (ADR 023)
	if _, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyPermissive), "execute_command", json.RawMessage(`{"command":"please help"}`)); err == nil {
		t.Errorf("expected Go floor to block subprocess 'please' even when policy.sexp returns 'allow")
	}
	// 3. reading .please/policy.sexp is still quarantined
	if _, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyPermissive), "read_file", json.RawMessage(`{"path":".please/policy.sexp"}`)); err == nil {
		t.Errorf("expected Go floor to quarantine .please/policy.sexp even when policy.sexp returns 'allow")
	}
	// 4. execute_command under standard policy is still blocked by Go floor
	if _, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStandard), "execute_command", json.RawMessage(`{"command":"git status"}`)); err == nil {
		t.Errorf("expected Go floor to block execute_command under standard policy even when policy.sexp returns 'allow")
	}
	// 5. CapabilityMap projects policy_hash
	capMap := BuildCapabilityMap(reg, string(domain.SandboxPolicyStandard), DefaultAllowedCommands, "")
	if capMap.PolicyHash != pe.Hash {
		t.Errorf("expected CapabilityMap.PolicyHash=%s, got %q", pe.Hash, capMap.PolicyHash)
	}
}

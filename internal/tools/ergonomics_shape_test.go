package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/domain"
)

// assertNonDeadEndRejection verifies ADR-0002 rejection ergonomics:
// every rejection must carry a machine-readable code, non-empty message,
// actionable hint, and serialize cleanly into a deterministic JSON envelope.
func assertNonDeadEndRejection(t *testing.T, err error, expectedCode string) *RejectionError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RejectionError with code %q, got nil", expectedCode)
	}
	var rej *RejectionError
	if !errors.As(err, &rej) || rej == nil {
		t.Fatalf("expected *RejectionError (code %q), got %T: %v", expectedCode, err, err)
	}
	if rej.Code != expectedCode {
		t.Errorf("expected rejection code %q, got %q (message: %q)", expectedCode, rej.Code, rej.Message)
	}
	if strings.TrimSpace(rej.Message) == "" {
		t.Errorf("rejection %q has empty Message", rej.Code)
	}
	if strings.TrimSpace(rej.Hint) == "" {
		t.Errorf("rejection %q has empty Hint (dead-end wall)", rej.Code)
	}

	formatted := FormatForModel(err)
	var env RejectionEnvelope
	if uErr := json.Unmarshal([]byte(formatted), &env); uErr != nil {
		t.Fatalf("FormatForModel(%q) did not produce valid JSON: %v\nraw: %s", rej.Code, uErr, formatted)
	}
	if env.OK {
		t.Errorf("expected envelope ok=false for %q", rej.Code)
	}
	if env.Error.Code != expectedCode || strings.TrimSpace(env.Error.Hint) == "" {
		t.Errorf("envelope missing code/hint for %q: %+v", expectedCode, env)
	}
	return rej
}

func TestShape_NoDeadEndRejections(t *testing.T) {
	ws := t.TempDir()
	reg := NewToolRegistry()
	reg.RegisterDefaults(ws)

	t.Run("TOOL_NOT_FOUND", func(t *testing.T) {
		_, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStandard), "nonexistent_tool", nil)
		rej := assertNonDeadEndRejection(t, err, "TOOL_NOT_FOUND")
		if len(rej.Alternatives) == 0 {
			t.Errorf("expected non-empty Alternatives for TOOL_NOT_FOUND")
		}
	})

	t.Run("INVALID_ARGS", func(t *testing.T) {
		_, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStandard), "read_file", json.RawMessage(`{invalid`))
		assertNonDeadEndRejection(t, err, "INVALID_ARGS")
	})

	t.Run("POLICY_DENIED_standard_exec", func(t *testing.T) {
		_, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStandard), "execute_command", json.RawMessage(`{"command":"ls"}`))
		rej := assertNonDeadEndRejection(t, err, "POLICY_DENIED")
		if len(rej.Alternatives) == 0 {
			t.Errorf("expected non-empty Alternatives for POLICY_DENIED")
		}
	})

	t.Run("POLICY_DENIED_strict_mutate", func(t *testing.T) {
		_, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStrict), "write_file", json.RawMessage(`{"path":"a.txt","content":"hi"}`))
		assertNonDeadEndRejection(t, err, "POLICY_DENIED")
	})

	t.Run("EMPTY_COMMAND", func(t *testing.T) {
		err := ParseAndValidatePipeline("   ", DefaultAllowedCommands)
		assertNonDeadEndRejection(t, err, "EMPTY_COMMAND")
	})

	t.Run("SUBSHELL_PROHIBITED", func(t *testing.T) {
		err := ParseAndValidatePipeline("echo $(whoami)", DefaultAllowedCommands)
		assertNonDeadEndRejection(t, err, "SUBSHELL_PROHIBITED")
	})

	t.Run("PROCESS_SUB_PROHIBITED", func(t *testing.T) {
		err := ParseAndValidatePipeline("diff <(ls) <(pwd)", DefaultAllowedCommands)
		assertNonDeadEndRejection(t, err, "PROCESS_SUB_PROHIBITED")
	})

	t.Run("SUDO_PROHIBITED", func(t *testing.T) {
		err := ParseAndValidatePipeline("sudo ls", DefaultAllowedCommands)
		assertNonDeadEndRejection(t, err, "SUDO_PROHIBITED")
	})

	t.Run("COMMAND_NOT_ALLOWED_please_ADR023", func(t *testing.T) {
		err := ParseAndValidatePipeline("please help", DefaultAllowedCommands)
		rej := assertNonDeadEndRejection(t, err, "COMMAND_NOT_ALLOWED")
		if !strings.Contains(rej.Hint, "ADR 023") || !strings.Contains(rej.Hint, "help") {
			t.Errorf("expected ADR 023 native tool hint for blocked 'please' subprocess, got: %q", rej.Hint)
		}
	})

	t.Run("COMMAND_NOT_ALLOWED_generic", func(t *testing.T) {
		err := ParseAndValidatePipeline("python3 -c 'print(1)'", DefaultAllowedCommands)
		rej := assertNonDeadEndRejection(t, err, "COMMAND_NOT_ALLOWED")
		if !strings.Contains(rej.Hint, "read_file") {
			t.Errorf("expected native tool suggestion in hint, got: %q", rej.Hint)
		}
	})

	t.Run("PATH_OUTSIDE_WORKSPACE", func(t *testing.T) {
		_, err := ValidateSafePath(ws, "../../etc/passwd")
		assertNonDeadEndRejection(t, err, "PATH_OUTSIDE_WORKSPACE")
	})

	t.Run("PATH_QUARANTINED_please_config", func(t *testing.T) {
		_, err := ValidateSafePath(ws, ".please/config.json")
		rej := assertNonDeadEndRejection(t, err, "PATH_QUARANTINED")
		if !strings.Contains(rej.Hint, "help") {
			t.Errorf("expected native tool hint for quarantined .please path, got: %q", rej.Hint)
		}
	})

	t.Run("PATH_QUARANTINED_secret", func(t *testing.T) {
		_, err := ValidateSafePath(ws, ".env.local")
		assertNonDeadEndRejection(t, err, "PATH_QUARANTINED")
	})

	t.Run("MISSING_ARGUMENT", func(t *testing.T) {
		_, err := reg.DispatchWithPolicy(context.Background(), string(domain.SandboxPolicyStandard), "read_file", json.RawMessage(`{}`))
		assertNonDeadEndRejection(t, err, "MISSING_ARGUMENT")
	})
}

func TestShape_CapabilityProjectionParityAndDeterminism(t *testing.T) {
	ws := t.TempDir()
	reg := NewToolRegistry()
	reg.RegisterDefaults(ws)

	policies := []string{
		string(domain.SandboxPolicyStrict),
		string(domain.SandboxPolicyStandard),
		string(domain.SandboxPolicyPermissive),
	}

	for _, pol := range policies {
		t.Run("policy_"+pol, func(t *testing.T) {
			capMap := BuildCapabilityMap(reg, pol, DefaultAllowedCommands, "")
			expectedTools := reg.GetToolsForPolicy(pol)

			if capMap.ToolCount != len(expectedTools) || len(capMap.Tools) != len(expectedTools) {
				t.Fatalf("policy %q: capability map tool count (%d) != GetToolsForPolicy (%d)", pol, capMap.ToolCount, len(expectedTools))
			}

			hasHelp := false
			for i, ct := range capMap.Tools {
				if ct.Name != expectedTools[i].Name {
					t.Errorf("policy %q: order mismatch at index %d: got %q, want %q", pol, i, ct.Name, expectedTools[i].Name)
				}
				if !IsToolAllowedForPolicy(expectedTools[i], pol) {
					t.Errorf("policy %q: projected tool %q is not allowed by IsToolAllowedForPolicy", pol, ct.Name)
				}
				if ct.Name == "help" {
					hasHelp = true
				}
			}
			if !hasHelp {
				t.Errorf("policy %q: 'help' tool must always be present in capability projection", pol)
			}

			if pol == string(domain.SandboxPolicyPermissive) {
				if len(capMap.AllowedShellCommands) == 0 {
					t.Errorf("permissive policy must project non-empty allowed_shell_commands")
				}
				for _, cmd := range capMap.AllowedShellCommands {
					if cmd == "please" || cmd == "please-acp" {
						t.Errorf("ADR 023 violation: %q must never appear in allowed_shell_commands", cmd)
					}
				}
			} else if len(capMap.AllowedShellCommands) > 0 {
				t.Errorf("policy %q must omit allowed_shell_commands, got %v", pol, capMap.AllowedShellCommands)
			}

			// Verify in-process `help` tool dispatch produces byte-identical deterministic JSON across calls
			out1, err := reg.DispatchWithPolicy(context.Background(), pol, "help", nil)
			if err != nil {
				t.Fatalf("help dispatch under %q failed: %v", pol, err)
			}
			out2, err := reg.DispatchWithPolicy(context.Background(), pol, "help", nil)
			if err != nil {
				t.Fatalf("second help dispatch under %q failed: %v", pol, err)
			}
			if out1 != out2 {
				t.Errorf("policy %q: help tool output is non-deterministic across invocations", pol)
			}

			var decoded CapabilityMap
			if err := json.Unmarshal([]byte(out1), &decoded); err != nil {
				t.Fatalf("help tool output is not valid CapabilityMap JSON: %v", err)
			}
			if decoded.Policy != pol || decoded.ToolCount != len(expectedTools) {
				t.Errorf("decoded help output mismatch: policy=%q count=%d (want %q, %d)", decoded.Policy, decoded.ToolCount, pol, len(expectedTools))
			}
		})
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecEval_InlineStdinFileHashAndBudget(t *testing.T) {
	t.Run("inline_eval", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := execEval([]string{"(+ 1 2.5)"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("execEval returned %d, stderr=%s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "3.5" {
			t.Errorf("got %q, want %q", got, "3.5")
		}
	})

	t.Run("stdin_eval_json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := execEval([]string{"--json"}, strings.NewReader(`(string-prefix? "go test ./..." "go test")`), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("execEval returned %d, stderr=%s", code, stderr.String())
		}
		var out evalJSONOutput
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("invalid JSON output: %v (%s)", err, stdout.String())
		}
		if !out.OK || out.Value != "true" || len(out.Hash) != 64 {
			t.Errorf("unexpected JSON output: %+v", out)
		}
	})

	t.Run("file_hash_without_eval", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy.sexp")
		// Contains a division by zero if evaluated; --hash must succeed without executing.
		if err := os.WriteFile(path, []byte(`(define (f) (/ 1 0))`), 0644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := execEval([]string{"--hash", "-f", path}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("execEval --hash returned %d, stderr=%s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); len(got) != 64 {
			t.Errorf("expected 64-char SHA-256 hash, got %q", got)
		}
	})

	t.Run("file_preload_with_trailing_expr", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy.sexp")
		if err := os.WriteFile(path, []byte(`(define (allow? tool cat p cmd) (if (string-prefix? p "internal/") 'deny 'allow))`), 0644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := execEval([]string{"-f", path, `(allow? "write_file" "mutate" "internal/eval.go" "")`}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("execEval -f + expr returned %d, stderr=%s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "deny" {
			t.Errorf("got %q, want %q", got, "deny")
		}
	})

	t.Run("step_budget_enforced_with_json_error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := execEval([]string{"--json", "--max-steps", "50", `(define (loop n) (loop (+ n 1))) (loop 0)`}, strings.NewReader(""), &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected non-zero exit code on budget exhaustion")
		}
		var out evalJSONOutput
		if err := json.Unmarshal(stderr.Bytes(), &out); err != nil {
			t.Fatalf("invalid JSON error: %v (%s)", err, stderr.String())
		}
		if out.OK || !strings.Contains(out.Error, "step budget exceeded") || len(out.Stack) == 0 {
			t.Errorf("unexpected error payload: %+v", out)
		}
	})
}

package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/lang"
)

const (
	evalSexpMaxFileBytes = 256 * 1024
	evalSexpMaxSteps     = 5000
	evalSexpMaxDepth     = 32
)

// EvalSexpTool constructs the read-only eval_sexp sensory tool backed by Layer 0 internal/lang.
// It supports inline expressions, workspace-scoped .sexp file preloading (respecting ValidateSafePath
// and quarantine rules), and canonical SHA-256 AST hashing with bounded evaluation budgets.
func EvalSexpTool(workspaceDir ...string) Tool {
	ws, prim := parseWorkspaceArgs(workspaceDir...)

	return Tool{
		Name:        "eval_sexp",
		Category:    domain.CategorySensory,
		Description: "Evaluate S-expressions with internal/lang. Pass 'file' to preload a workspace .sexp file, 'expr' for inline expressions (or both to run 'expr' against 'file' definitions), 'hash_only': true for canonical SHA-256 AST hashing, and 'pretty': true for indented output. Pure computation with no side effects; use read_file/edit_file to inspect or modify files.",
		Interactive: false,
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"expr": map[string]interface{}{
					"type":        "string",
					"description": "S-expression(s) to evaluate. When combined with 'file', evaluates after the file's definitions in the same environment.",
				},
				"file": map[string]interface{}{
					"type":        "string",
					"description": "Optional workspace-relative path to a .sexp file to parse/preload first (e.g. 'examples/basic_policy.sexp').",
				},
				"hash_only": map[string]interface{}{
					"type":        "boolean",
					"description": "When true, parse and return only the canonical SHA-256 AST hash without evaluating (useful for data-only fixtures or policy_hash checks).",
				},
				"pretty": map[string]interface{}{
					"type":        "boolean",
					"description": "When true, pretty-print the evaluated result with 2-space indentation.",
				},
			},
		},
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			exprSrc, _ := args["expr"].(string)
			filePath, _ := args["file"].(string)
			hashOnly, _ := args["hash_only"].(bool)
			pretty, _ := args["pretty"].(bool)

			exprSrc = strings.TrimSpace(exprSrc)
			filePath = strings.TrimSpace(filePath)

			if exprSrc == "" && filePath == "" {
				return "", fmt.Errorf("eval_sexp requires 'expr', 'file', or both (e.g. {\"expr\": \"(+ 1 2)\"} or {\"file\": \"examples/basic_policy.sexp\", \"expr\": \"(allow? \\\"read_file\\\" \\\"sensory\\\" \\\"README.md\\\" \\\"\\\")\"})")
			}

			var fileExprs []lang.Value
			if filePath != "" {
				safePath, err := ValidateSafePath(ws, filePath, prim)
				if err != nil {
					return "", err
				}
				info, err := os.Stat(safePath)
				if err != nil {
					return "", fmt.Errorf("failed to stat %q: %w", filePath, err)
				}
				if info.IsDir() {
					return "", fmt.Errorf("%q is a directory, expected a .sexp file", filePath)
				}
				if info.Size() > evalSexpMaxFileBytes {
					return "", fmt.Errorf("file %q exceeds %d byte limit for eval_sexp", filePath, evalSexpMaxFileBytes)
				}
				raw, err := os.ReadFile(safePath)
				if err != nil {
					return "", fmt.Errorf("failed to read %q: %w", filePath, err)
				}
				if strings.TrimSpace(string(raw)) == "" {
					return "", fmt.Errorf("file %q is empty", filePath)
				}
				parsed, err := lang.Parse(string(raw))
				if err != nil {
					return "", fmt.Errorf("parse error in %q: %w", filePath, err)
				}
				fileExprs = parsed
			}

			var inlineExprs []lang.Value
			if exprSrc != "" {
				parsed, err := lang.Parse(exprSrc)
				if err != nil {
					return "", fmt.Errorf("parse error in expr: %w", err)
				}
				inlineExprs = parsed
			}

			// Compute canonical AST hash matching `please eval --hash` and CompilePolicy.
			hashExprs := make([]lang.Value, 0, len(fileExprs)+len(inlineExprs))
			hashExprs = append(hashExprs, fileExprs...)
			hashExprs = append(hashExprs, inlineExprs...)
			astHash := canonicalSexpHash(hashExprs)

			if hashOnly {
				if filePath != "" && exprSrc == "" {
					return fmt.Sprintf("hash: %s (file: %s, forms: %d)", astHash, filePath, len(fileExprs)), nil
				}
				return fmt.Sprintf("hash: %s (forms: %d)", astHash, len(hashExprs)), nil
			}

			env := lang.DefaultEnv().Seal().Fork()
			budget := lang.EvalBudget{
				MaxSteps: evalSexpMaxSteps,
				MaxDepth: evalSexpMaxDepth,
			}

			var val lang.Value = lang.Nil{}
			if len(fileExprs) > 0 {
				var err error
				val, err = lang.EvalAllContext(ctx, fileExprs, env, budget)
				if err != nil {
					return "", formatEvalSexpError(err, filePath)
				}
			}
			if len(inlineExprs) > 0 {
				var err error
				val, err = lang.EvalAllContext(ctx, inlineExprs, env, budget)
				if err != nil {
					return "", formatEvalSexpError(err, "")
				}
			}

			rendered := lang.Format(val)
			if pretty {
				rendered = lang.PrettyPrint(val)
			}

			if filePath != "" {
				fileHash := canonicalSexpHash(fileExprs)
				return fmt.Sprintf("%s\n[file: %s | file_hash: %s]", rendered, filePath, fileHash[:12]), nil
			}
			return fmt.Sprintf("%s\n[hash: %s]", rendered, astHash[:12]), nil
		},
	}
}

func canonicalSexpHash(exprs []lang.Value) string {
	var astRoot lang.Value
	if len(exprs) == 1 {
		astRoot = exprs[0]
	} else {
		astRoot = lang.List{Items: exprs}
	}
	return lang.Hash(astRoot)
}

func formatEvalSexpError(err error, filePath string) error {
	var ee *lang.EvalError
	stack := ""
	if errors.As(err, &ee) && ee != nil && len(ee.Frames) > 0 {
		stack = fmt.Sprintf(" (stack: %s)", ee.FormatStack())
	}
	hint := ""
	if filePath == "" && strings.Contains(err.Error(), "undefined symbol") && strings.Contains(err.Error(), ".sexp") {
		hint = "; hint: pass workspace file paths via the 'file' parameter instead of 'expr'"
	}
	if filePath != "" {
		return fmt.Errorf("eval error in %q: %w%s", filePath, err, stack)
	}
	return fmt.Errorf("%w%s%s", err, stack, hint)
}

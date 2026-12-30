package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/lang"
)

// PolicyDecision is the tri-state outcome returned by a workspace policy.sexp predicate.
type PolicyDecision string

const (
	// DecisionAllow approves the tool call above the Go security floor without prompting.
	DecisionAllow PolicyDecision = "allow"
	// DecisionAsk routes the tool call through the interactive PermissionGate.
	DecisionAsk PolicyDecision = "ask"
	// DecisionDeny rejects the tool call with a structured POLICY_SCRIPT_DENIED envelope.
	DecisionDeny PolicyDecision = "deny"
)

// PolicyVerdict pairs a PolicyDecision with an optional human-authored rejection hint.
type PolicyVerdict struct {
	Decision PolicyDecision
	Hint     string
}

const (
	policyLoadMaxSteps = 5000
	policyEvalMaxSteps = 1000
	policyMaxDepth     = 32
)

// PolicyEngine holds a compiled, sealed S-expression tool policy predicate (.please/policy.sexp).
// It runs strictly ABOVE the hardcoded Go security floor (ADR 011 / ADR 023) and can never
// weaken path quarantine, workspace containment, sudo/subshell bans, or blocked `please` subprocesses.
type PolicyEngine struct {
	Hash       string
	SourcePath string
	env        *lang.Env
}

// CompilePolicy parses, validates, seals, and hashes an S-expression policy program.
// The program must bind `allow?` to a callable accepting (tool category path command).
func CompilePolicy(src, sourcePath string) (*PolicyEngine, error) {
	exprs, err := lang.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("failed to parse policy %q: %w", sourcePath, err)
	}
	if len(exprs) == 0 {
		return nil, fmt.Errorf("policy %q is empty; must define (allow? tool category path command)", sourcePath)
	}

	var astRoot lang.Value
	if len(exprs) == 1 {
		astRoot = exprs[0]
	} else {
		astRoot = lang.List{Items: exprs}
	}
	hash := lang.Hash(astRoot)

	env := lang.DefaultEnv()
	if _, err := lang.EvalAllContext(context.Background(), exprs, env, lang.EvalBudget{
		MaxSteps: policyLoadMaxSteps,
		MaxDepth: policyMaxDepth,
	}); err != nil {
		return nil, fmt.Errorf("failed to initialize policy %q: %w", sourcePath, err)
	}

	allowVal, ok := env.Get("allow?")
	if !ok {
		return nil, fmt.Errorf("policy %q must define predicate 'allow?'", sourcePath)
	}
	switch allowVal.(type) {
	case *lang.Closure, *lang.Builtin:
	default:
		return nil, fmt.Errorf("policy %q symbol 'allow?' must be callable, got %s", sourcePath, lang.Format(allowVal))
	}

	env.Seal()
	return &PolicyEngine{
		Hash:       hash,
		SourcePath: sourcePath,
		env:        env,
	}, nil
}

// LoadPolicyFile reads and compiles an S-expression policy from path.
func LoadPolicyFile(path string) (*PolicyEngine, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return CompilePolicy(string(raw), path)
}

// DiscoverWorkspacePolicy loads <workspaceDir>/.please/policy.sexp when present.
// Returns (nil, nil) when no policy file exists.
func DiscoverWorkspacePolicy(workspaceDir string) (*PolicyEngine, error) {
	ws := strings.TrimSpace(workspaceDir)
	if ws == "" {
		ws = "."
	}
	candidate := filepath.Join(ws, ".please", "policy.sexp")
	if _, err := os.Stat(candidate); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return LoadPolicyFile(candidate)
}

// Evaluate invokes (allow? toolName category path command) in a forked child environment
// with tight EvalBudget bounds. On any runtime error, budget exhaustion, or unrecognized
// return value, Evaluate fails closed with DecisionDeny.
func (p *PolicyEngine) Evaluate(ctx context.Context, toolName string, category domain.ToolCategory, rawArgs json.RawMessage) (PolicyVerdict, error) {
	if p == nil || p.env == nil {
		return PolicyVerdict{Decision: DecisionAsk}, nil
	}

	var pathArg, cmdArg string
	if len(rawArgs) > 0 {
		var parsed map[string]interface{}
		if err := json.Unmarshal(rawArgs, &parsed); err == nil && parsed != nil {
			if s, ok := parsed["path"].(string); ok {
				pathArg = s
			}
			if s, ok := parsed["command"].(string); ok {
				cmdArg = s
			}
		}
	}

	callExpr := lang.List{
		Items: []lang.Value{
			lang.Symbol("allow?"),
			lang.String(toolName),
			lang.String(string(category)),
			lang.String(pathArg),
			lang.String(cmdArg),
		},
	}

	res, err := lang.EvalContext(ctx, callExpr, p.env.Fork(), lang.EvalBudget{
		MaxSteps: policyEvalMaxSteps,
		MaxDepth: policyMaxDepth,
	})
	if err != nil {
		return PolicyVerdict{
			Decision: DecisionDeny,
			Hint:     fmt.Sprintf("Workspace policy.sexp failed during evaluation (%v); failing closed. Call 'help' or ask the operator to review policy.sexp.", err),
		}, err
	}

	verdict, err := parsePolicyVerdict(res)
	if err != nil {
		return PolicyVerdict{
			Decision: DecisionDeny,
			Hint:     fmt.Sprintf("Workspace policy.sexp returned an invalid decision (%v); failing closed. Expected 'allow, 'ask, 'deny, or (list 'deny \"hint\").", err),
		}, err
	}
	return verdict, nil
}

func parsePolicyVerdict(val lang.Value) (PolicyVerdict, error) {
	switch v := val.(type) {
	case lang.Bool:
		if bool(v) {
			return PolicyVerdict{Decision: DecisionAllow}, nil
		}
		return PolicyVerdict{Decision: DecisionDeny}, nil
	case lang.Symbol:
		switch strings.ToLower(string(v)) {
		case string(DecisionAllow):
			return PolicyVerdict{Decision: DecisionAllow}, nil
		case string(DecisionAsk):
			return PolicyVerdict{Decision: DecisionAsk}, nil
		case string(DecisionDeny):
			return PolicyVerdict{Decision: DecisionDeny}, nil
		}
	case lang.List:
		if len(v.Items) == 2 {
			sym, okSym := v.Items[0].(lang.Symbol)
			hint, okHint := v.Items[1].(lang.String)
			if okSym && okHint && strings.EqualFold(string(sym), string(DecisionDeny)) {
				return PolicyVerdict{Decision: DecisionDeny, Hint: string(hint)}, nil
			}
		}
	}
	return PolicyVerdict{Decision: DecisionDeny}, fmt.Errorf("unexpected policy return value %s", lang.Format(val))
}

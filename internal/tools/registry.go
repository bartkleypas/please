package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bartkleypas/please/internal/domain"
)

// Tool defines an external function that the LLM can call.
type Tool struct {
	Name        string              `json:"name"`
	Category    domain.ToolCategory `json:"category,omitempty"` // Turns out, pretty important now :D
	Description string              `json:"description"`
	Parameters  interface{}         `json:"parameters"` // JSON Schema for the tool's arguments
	Function    func(ctx context.Context, args map[string]interface{}) (string, error)
	Interactive bool `json:"interactive"` // If true, requires user approval before execution
}

// ToolRegistry maintains a collection of available tools and an optional compiled policy.sexp predicate.
type ToolRegistry struct {
	Tools        map[string]Tool
	PolicyEngine *PolicyEngine
}

// SetPolicyEngine attaches a compiled workspace PolicyEngine to the registry.
func (r *ToolRegistry) SetPolicyEngine(pe *PolicyEngine) {
	if r == nil {
		return
	}
	r.PolicyEngine = pe
}

// GetPolicyEngine returns the attached PolicyEngine, or nil if none is loaded.
func (r *ToolRegistry) GetPolicyEngine() *PolicyEngine {
	if r == nil {
		return nil
	}
	return r.PolicyEngine
}

// NewToolRegistry creates a new empty registry.
func NewToolRegistry() *ToolRegistry {
	return &ToolRegistry{
		Tools: make(map[string]Tool),
	}
}

// Register adds a tool to the registry.
func (r *ToolRegistry) Register(t Tool) {
	r.Tools[t.Name] = t
}

// RegisterDefaults populates the registry with standard built-in cybernetic tools scoped to workspaceDir.
// Might change shape now that each tool has its own internal priority?
func (r *ToolRegistry) RegisterDefaults(workspaceDir ...string) {
	ws, prim := parseWorkspaceArgs(workspaceDir...)

	for _, t := range SensoryTools(ws, prim) {
		r.Register(t)
	}
	r.Register(HelpTool(r))
	for _, t := range MutateTools(ws, prim) {
		r.Register(t)
	}
	for _, t := range ExecTools(ws) {
		r.Register(t)
	}
}

// RegisterMemory registers all cybernetic memory_* tools bound to store.
func (r *ToolRegistry) RegisterMemory(store MemoryStore, defaultScope ...string) {
	if store == nil {
		return
	}
	for _, t := range MemoryTools(store, defaultScope...) {
		r.Register(t)
	}
}

// RegisterObservationStore registers the inspect_receipt sensory tool (ADR 021).
func (r *ToolRegistry) RegisterObservationStore(store ObservationStore, legacyResolver LegacyObservationResolver) {
	if store == nil && legacyResolver == nil {
		return
	}
	r.Register(InspectReceiptTool(store, legacyResolver))
}

// RegisterDelegation registers the spawn_subagent tool bound to runner, as well as
// reconcile_subagent and inspect_subagent if runner implements SubagentReconciler/SubagentAuditor (ADR 022).
func (r *ToolRegistry) RegisterDelegation(runner SubagentRunner) {
	if runner == nil {
		return
	}
	r.Register(SpawnSubagentTool(runner))
	if rec, ok := runner.(SubagentReconciler); ok {
		r.Register(ReconcileSubagentTool(rec))
	}
	if aud, ok := runner.(SubagentAuditor); ok {
		r.Register(InspectSubagentTool(aud))
	}
}

// RegisterReconciliation registers the reconcile_subagent tool bound to reconciler.
func (r *ToolRegistry) RegisterReconciliation(reconciler SubagentReconciler) {
	if reconciler == nil {
		return
	}
	r.Register(ReconcileSubagentTool(reconciler))
}

// RegisterAuditor registers the inspect_subagent tool bound to auditor.
func (r *ToolRegistry) RegisterAuditor(auditor SubagentAuditor) {
	if auditor == nil {
		return
	}
	r.Register(InspectSubagentTool(auditor))
}

// RegisterDefaultTools registers all default tools into the provided registry scoped to workspaceDir.
// Also actual surface area in the `engine` package.
func RegisterDefaultTools(registry *ToolRegistry, workspaceDir ...string) {
	registry.RegisterDefaults(workspaceDir...)
}

// GetDefaultTools returns a slice of standard built-in tools scoped to workspaceDir.
func GetDefaultTools(workspaceDir ...string) []Tool {
	reg := NewToolRegistry()
	reg.RegisterDefaults(workspaceDir...)
	return reg.GetTools()
}

// IsToolAllowedForPolicy reports whether tool t is permitted under the given sandbox policy.
func IsToolAllowedForPolicy(t Tool, policy string) bool {
	pol := strings.ToLower(strings.TrimSpace(policy))
	if pol == "" {
		pol = string(domain.SandboxPolicyStandard)
	}
	switch pol {
	case string(domain.SandboxPolicyPermissive):
		return true
	case string(domain.SandboxPolicyStrict):
		return t.Category == domain.CategorySensory
	case string(domain.SandboxPolicyStandard):
		fallthrough
	default:
		return t.Name != "execute_command"
	}
}

// Dispatch parses raw JSON arguments and invokes the named tool.
func (r *ToolRegistry) Dispatch(ctx context.Context, name string, rawArgs json.RawMessage) (string, error) {
	tool, ok := r.Tools[name]
	if !ok {
		pol := SandboxPolicyFromContext(ctx)
		alts := r.toolNamesForPolicy(pol)
		return "", NewRejectionError(
			"TOOL_NOT_FOUND",
			fmt.Sprintf("tool not found: %s", name),
			fmt.Sprintf("Tool %q is not registered. Call 'help' to inspect all permitted tools, or choose from: %s.", name, strings.Join(alts, ", ")),
			alts...,
		)
	}

	var args map[string]interface{}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "", &RejectionError{
				Code:         "INVALID_ARGS",
				Message:      fmt.Sprintf("failed to parse tool arguments: %v", err),
				Hint:         fmt.Sprintf("Provide valid JSON object arguments for tool %q. Call 'help' to inspect required arguments.", name),
				Alternatives: []string{name, "help"},
				Err:          err,
			}
		}
	} else {
		args = make(map[string]interface{})
	}

	return tool.Function(ctx, args)
}

// DispatchWithPolicy validates that the named tool is permitted under the active sandbox policy
// before parsing arguments and invoking the tool function (ADR 023).
func (r *ToolRegistry) DispatchWithPolicy(ctx context.Context, policy string, name string, rawArgs json.RawMessage) (string, error) {
	pol := NormalizeSandboxPolicy(policy)
	ctx = WithSandboxPolicy(ctx, pol)

	tool, ok := r.Tools[name]
	if !ok {
		alts := r.toolNamesForPolicy(pol)
		return "", NewRejectionError(
			"TOOL_NOT_FOUND",
			fmt.Sprintf("tool not found: %s", name),
			fmt.Sprintf("Tool %q is not registered under %q policy. Call 'help' to inspect permitted tools, or choose from: %s.", name, pol, strings.Join(alts, ", ")),
			alts...,
		)
	}
	if !IsToolAllowedForPolicy(tool, pol) {
		alts := r.toolNamesForPolicy(pol)
		return "", NewRejectionError(
			"POLICY_DENIED",
			fmt.Sprintf("security error: tool %q (category %q) is prohibited under %q sandbox policy", name, tool.Category, pol),
			fmt.Sprintf("Tool %q is disabled under %q policy. Call 'help' to view allowed capabilities, or use one of: %s.", name, pol, strings.Join(alts, ", ")),
			alts...,
		)
	}
	// Layer B: optional workspace .please/policy.sexp predicate (runs above the Go security floor)
	if r.PolicyEngine != nil {
		verdict, _ := r.PolicyEngine.Evaluate(ctx, name, tool.Category, rawArgs)
		if verdict.Decision == DecisionDeny {
			hint := verdict.Hint
			if strings.TrimSpace(hint) == "" {
				hint = fmt.Sprintf("Tool %q call was denied by workspace .please/policy.sexp. Call 'help' to review permitted tools or adjust your arguments.", name)
			}
			return "", NewRejectionError(
				"POLICY_SCRIPT_DENIED",
				fmt.Sprintf("security error: tool %q denied by workspace policy.sexp", name),
				hint,
				"help",
			)
		}
	}
	return r.Dispatch(ctx, name, rawArgs)
}

func (r *ToolRegistry) toolNamesForPolicy(policy string) []string {
	if r == nil {
		return nil
	}
	allowed := r.GetToolsForPolicy(policy)
	names := make([]string, 0, len(allowed))
	for _, t := range allowed {
		names = append(names, t.Name)
	}
	return names
}

// categoryPriority maps ToolCategory to deterministic sequence weights.
// Follows the Unix paradigm: Sensory/Read -> Mutate/Write -> Execute/Verify.
func categoryPriority(c domain.ToolCategory) int {
	switch c {
	case domain.CategorySensory:
		return 10
	case domain.CategoryMutate:
		return 20
	case domain.CategoryExecute:
		return 30
	default:
		return 99
	}
}

// GetTools returns a deterministically ordered slice of all registered tools.
// Preserves prompt prefix stability for 100% LLM KV cache reuse across turns.
func (r *ToolRegistry) GetTools() []Tool {
	tools := make([]Tool, 0, len(r.Tools))
	for _, t := range r.Tools {
		tools = append(tools, t)
	}
	// So the below map derivation changes shape too.
	sort.Slice(tools, func(i, j int) bool {
		pi := categoryPriority(tools[i].Category)
		pj := categoryPriority(tools[j].Category)
		if pi != pj {
			return pi < pj
		}
		return tools[i].Name < tools[j].Name
	})
	return tools
}

// GetToolsForPolicy returns tools filtered and ordered according to the active sandbox policy:
// - SandboxPolicyStrict: only CategorySensory tools (read-only perception). Drops Mutate and Execute.
// - SandboxPolicyStandard (default): CategorySensory + CategoryMutate (workspace modifications). Drops Execute.
// - SandboxPolicyPermissive: all tool categories (CategorySensory, CategoryMutate, CategoryExecute).
func (r *ToolRegistry) GetToolsForPolicy(policy string) []Tool {
	allTools := r.GetTools()
	pol := strings.ToLower(strings.TrimSpace(policy))
	if pol == "" {
		pol = string(domain.SandboxPolicyStandard)
	}

	if pol == string(domain.SandboxPolicyPermissive) {
		return allTools
	}

	filtered := make([]Tool, 0, len(allTools))
	for _, t := range allTools {
		switch pol {
		case string(domain.SandboxPolicyStrict):
			if t.Category == domain.CategorySensory {
				filtered = append(filtered, t)
			}
		case string(domain.SandboxPolicyStandard):
			fallthrough
		default:
			if (t.Category != domain.CategoryExecute || t.Name == "spawn_subagent" || t.Name == "reconcile_subagent") && t.Name != "execute_command" {
				filtered = append(filtered, t)
			}
		}
	}
	return filtered
}

// Spec converts a Tool into a lightweight schema specification for LLM function calling.
func (t Tool) Spec() domain.ToolSpec {
	return domain.ToolSpec{
		Name:        t.Name,
		Category:    t.Category,
		Description: t.Description,
		Parameters:  t.Parameters,
		Interactive: t.Interactive,
	}
}

// Specs converts a slice of Tools into a slice of domain.ToolSpec.
func Specs(tools []Tool) []domain.ToolSpec {
	specs := make([]domain.ToolSpec, len(tools))
	for i, t := range tools {
		specs[i] = t.Spec()
	}
	return specs
}

// GetToolSpecsForPolicy returns tool specifications filtered and ordered according to the active sandbox policy.
func (r *ToolRegistry) GetToolSpecsForPolicy(policy string) []domain.ToolSpec {
	return Specs(r.GetToolsForPolicy(policy))
}

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bartkleypas/please/internal/domain"
)

// CapabilityTool describes a single callable tool in the compiled capability projection.
type CapabilityTool struct {
	Name         string              `json:"name"`
	Category     domain.ToolCategory `json:"category"`
	Description  string              `json:"description"`
	Interactive  bool                `json:"interactive"`
	RequiredArgs []string            `json:"required_args,omitempty"`
	OptionalArgs []string            `json:"optional_args,omitempty"`
}

// CapabilityMap is the deterministic, policy-aware projection of what is callable in a session.
// It is shared verbatim between the model-facing `help` tool and the `please help` / `please capabilities` CLI.
type CapabilityMap struct {
	Tool                 string           `json:"tool"`
	Policy               string           `json:"policy"`
	PolicyHash           string           `json:"policy_hash,omitempty"`
	CategoryFilter       string           `json:"category_filter,omitempty"`
	Summary              string           `json:"summary"`
	ToolCount            int              `json:"tool_count"`
	Tools                []CapabilityTool `json:"tools"`
	AllowedShellCommands []string         `json:"allowed_shell_commands,omitempty"`
	NextHint             string           `json:"next_hint"`
}

// NormalizeSandboxPolicy normalizes policy strings to strict, standard, or permissive.
func NormalizeSandboxPolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case string(domain.SandboxPolicyStrict):
		return string(domain.SandboxPolicyStrict)
	case string(domain.SandboxPolicyPermissive):
		return string(domain.SandboxPolicyPermissive)
	default:
		return string(domain.SandboxPolicyStandard)
	}
}

// BuildCapabilityMap builds a deterministic, policy-filtered capability projection from reg.
func BuildCapabilityMap(reg *ToolRegistry, policy string, allowedShell []string, categoryFilter string) CapabilityMap {
	pol := NormalizeSandboxPolicy(policy)
	catFilter := strings.ToLower(strings.TrimSpace(categoryFilter))

	var policyTools []Tool
	if reg != nil {
		policyTools = reg.GetToolsForPolicy(pol)
	}

	capTools := make([]CapabilityTool, 0, len(policyTools))
	for _, t := range policyTools {
		if catFilter != "" && strings.ToLower(string(t.Category)) != catFilter {
			continue
		}
		reqArgs := extractRequiredArgs(t.Parameters)
		capTools = append(capTools, CapabilityTool{
			Name:         t.Name,
			Category:     t.Category,
			Description:  t.Description,
			Interactive:  t.Interactive,
			RequiredArgs: reqArgs,
			OptionalArgs: extractOptionalArgs(t.Parameters, reqArgs),
		})
	}

	var shellList []string
	if pol == string(domain.SandboxPolicyPermissive) {
		src := allowedShell
		if len(src) == 0 {
			src = DefaultAllowedCommands
		}
		seen := make(map[string]struct{}, len(src))
		for _, cmd := range src {
			c := strings.TrimSpace(cmd)
			// ADR 023: never advertise `please` as an allowed subprocess.
			if c == "" || c == "please" || c == "please-acp" {
				continue
			}
			if _, ok := seen[c]; ok {
				continue
			}
			seen[c] = struct{}{}
			shellList = append(shellList, c)
		}
		sort.Strings(shellList)
	}

	summary := capabilitySummaryForPolicy(pol)
	nextHint := capabilityNextHintForPolicy(pol, catFilter)

	policyHash := ""
	if reg != nil && reg.PolicyEngine != nil {
		policyHash = reg.PolicyEngine.Hash
	}

	return CapabilityMap{
		Tool:                 "please",
		Policy:               pol,
		PolicyHash:           policyHash,
		CategoryFilter:       catFilter,
		Summary:              summary,
		ToolCount:            len(capTools),
		Tools:                capTools,
		AllowedShellCommands: shellList,
		NextHint:             nextHint,
	}
}

func capabilitySummaryForPolicy(pol string) string {
	switch pol {
	case string(domain.SandboxPolicyStrict):
		return "Read-only sensory perception; file mutations and shell execution are disabled."
	case string(domain.SandboxPolicyPermissive):
		return "Full workspace access: sensory, file mutation, and allow-listed shell execution (gated by operator consent)."
	default:
		return "Standard workspace mode: sensory perception and workspace file mutations are enabled; shell execution is disabled."
	}
}

func capabilityNextHintForPolicy(pol, catFilter string) string {
	if catFilter != "" {
		return fmt.Sprintf("Filtered to category %q under %q policy. Call help without a category to inspect all permitted tools.", catFilter, pol)
	}
	switch pol {
	case string(domain.SandboxPolicyStrict):
		return "Use read_file, list_directory, and grep_search to inspect the workspace; mutations and execute_command are blocked under strict policy."
	case string(domain.SandboxPolicyPermissive):
		return "Prefer native sensory/mutate tools for file inspection and edits; use execute_command only with commands in allowed_shell_commands (no subshells or sudo)."
	default:
		return "Use native sensory tools (read_file, list_directory, grep_search) and mutate tools (edit_file, write_file). Shell execute_command is disabled under standard policy."
	}
}

func extractRequiredArgs(params interface{}) []string {
	schema, ok := params.(map[string]interface{})
	if !ok || schema == nil {
		return nil
	}
	rawReq, ok := schema["required"]
	if !ok || rawReq == nil {
		return nil
	}
	var out []string
	switch v := rawReq.(type) {
	case []string:
		out = append(out, v...)
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	if len(out) > 1 {
		sort.Strings(out)
	}
	return out
}

func extractOptionalArgs(params interface{}, required []string) []string {
	schema, ok := params.(map[string]interface{})
	if !ok || schema == nil {
		return nil
	}
	props, ok := schema["properties"].(map[string]interface{})
	if !ok || len(props) == 0 {
		return nil
	}
	reqSet := make(map[string]struct{}, len(required))
	for _, r := range required {
		reqSet[r] = struct{}{}
	}
	var out []string
	for name := range props {
		if _, isReq := reqSet[name]; isReq || name == "" {
			continue
		}
		out = append(out, name)
	}
	if len(out) > 1 {
		sort.Strings(out)
	}
	return out
}

// HelpTool constructs the in-process `help` sensory tool projecting the active capability map.
// Permitted in all sandbox policies (strict, standard, permissive) without subprocess execution (ADR 023).
func HelpTool(reg *ToolRegistry, allowedShell ...[]string) Tool {
	var allowed []string
	if len(allowedShell) > 0 {
		allowed = allowedShell[0]
	}

	return Tool{
		Name:        "help",
		Category:    domain.CategorySensory,
		Description: "Inspect the compiled, policy-aware capability map of tools and commands permitted in this session.",
		Interactive: false,
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"category": map[string]interface{}{
					"type":        "string",
					"description": "Optional category filter: 'sensory', 'mutate', or 'execute'. Omit to list all permitted tools.",
					"enum":        []string{"sensory", "mutate", "execute"},
				},
			},
		},
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			categoryFilter := ""
			if raw, ok := args["category"]; ok && raw != nil {
				s, ok := raw.(string)
				if !ok {
					return "", NewRejectionError(
						"INVALID_ARGS",
						"invalid 'category' argument: expected string",
						"Pass category as one of 'sensory', 'mutate', or 'execute', or omit it to view all tools.",
						"help",
					)
				}
				categoryFilter = strings.ToLower(strings.TrimSpace(s))
				if categoryFilter != "" &&
					categoryFilter != string(domain.CategorySensory) &&
					categoryFilter != string(domain.CategoryMutate) &&
					categoryFilter != string(domain.CategoryExecute) {
					return "", NewRejectionError(
						"INVALID_ARGS",
						fmt.Sprintf("unknown category %q", categoryFilter),
						"Valid categories are 'sensory', 'mutate', and 'execute'. Omit category to list all permitted tools.",
						"sensory", "mutate", "execute",
					)
				}
			}

			policy := SandboxPolicyFromContext(ctx)
			capMap := BuildCapabilityMap(reg, policy, allowed, categoryFilter)
			b, err := json.MarshalIndent(capMap, "", "  ")
			if err != nil {
				return "", fmt.Errorf("failed to marshal capability map: %w", err)
			}
			return string(b), nil
		},
	}
}

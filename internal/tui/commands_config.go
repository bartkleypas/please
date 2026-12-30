package tui

import (
	"fmt"
	"strings"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/providers"
	tea "github.com/charmbracelet/bubbletea"
)

func (m *Model) syncProviderOptions() {
	if m.Config.Server == nil {
		return
	}
	target := m.Provider
	if lhp, ok := m.Provider.(*engine.LocalHarnessProvider); ok {
		target = lhp.RawProvider()
	}
	if op, ok := target.(*providers.OllamaProvider); ok {
		op.Options = m.Config.Server.Options
	} else if op, ok := target.(*providers.OpenAIProvider); ok {
		op.Options = m.Config.Server.Options
	}
}

type ConfigCommand struct{}

// Execute opens the interactive ConfigLayer on the ViewStack.
// Individual /config <subcommand> arguments have been retired in favor of the modal editor.
func (c *ConfigCommand) Execute(m *Model, args []string) (tea.Model, tea.Cmd) {
	if len(args) > 0 {
		m.Notification = "Individual /config subcommands were replaced by the interactive /config screen (↑/↓ or j/k, Enter to edit)."
	}
	m.ensureViewStack()
	m.ViewStack.Push(NewConfigLayer(m))
	return m, nil
}

// applyConfigField validates, applies, synchronizes, and persists a single configuration field.
// Used by ConfigEditOverlay and unit tests.
func applyConfigField(m *Model, key, rawValue string) (string, error) {
	if m.Config == nil {
		m.Config = config.NewDefaultConfig()
	}
	if m.Config.Server == nil {
		m.Config.Server = &config.ServerConfig{}
	}
	if m.Config.Client == nil {
		m.Config.Client = &config.ClientConfig{}
	}

	key = strings.ToLower(strings.TrimSpace(key))
	value := strings.Trim(strings.TrimSpace(rawValue), "\"'")
	var notice string

	switch key {
	case "model":
		m.Config.Server.Model = value
		if op, ok := m.Provider.(*providers.OllamaProvider); ok {
			op.Model = value
		} else if op, ok := m.Provider.(*providers.OpenAIProvider); ok {
			op.Model = value
		}
		notice = "Model updated to " + value
	case "endpoint":
		if op, ok := m.Provider.(*providers.OllamaProvider); ok {
			value = providers.NormalizeOllamaEndpoint(value)
			op.Endpoint = value
		} else if op, ok := m.Provider.(*providers.OpenAIProvider); ok {
			value = providers.NormalizeOpenAIEndpoint(value)
			op.Endpoint = value
		}
		m.Config.Server.Endpoint = value
		notice = "Endpoint updated to " + value
	case "workspace", "dir", "root", "workdir":
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" || value == "." || value == "" {
			m.Config.Server.WorkspaceDir = ""
			m.Manager.RegisterDefaultTools(".")
			notice = "Workspace directory reset to current directory."
		} else {
			m.Config.Server.WorkspaceDir = value
			m.Manager.RegisterDefaultTools(m.Config.GetWorkspaceDir())
			notice = fmt.Sprintf("Workspace directory set to %s", m.Config.GetWorkspaceDir())
		}
	case "key", "encryption_key", "encryption":
		valLower := strings.ToLower(value)
		if value == "" || valLower == "default" || valLower == "reset" || valLower == "none" || valLower == "clear" || valLower == "off" {
			m.Config.Server.EncryptionKey = ""
			notice = "Encryption key cleared."
		} else {
			m.Config.Server.EncryptionKey = value
			notice = "Encryption key updated."
		}
	case "pacing":
		switch strings.ToLower(value) {
		case "on", "true", "yes":
			pacing := true
			m.Config.Client.NaturalPacing = &pacing
			notice = "Natural reading pacing enabled."
		case "off", "false", "no":
			pacing := false
			m.Config.Client.NaturalPacing = &pacing
			notice = "Natural reading pacing disabled."
		default:
			return "", fmt.Errorf("expected 'on' or 'off'")
		}
	case "bell", "bell_on_turn_complete":
		switch strings.ToLower(value) {
		case "on", "true", "yes":
			bell := true
			m.Config.Client.BellOnTurnComplete = &bell
			notice = "🔔 Terminal bell enabled (ASCII 0x07 / \\a)"
		case "off", "false", "no":
			bell := false
			m.Config.Client.BellOnTurnComplete = &bell
			notice = "🔕 Terminal bell disabled"
		default:
			return "", fmt.Errorf("expected 'on' or 'off'")
		}
	case "worktree", "worktrees", "worktree_isolation":
		switch strings.ToLower(value) {
		case "on", "true", "yes", "enable", "enabled":
			wt := true
			m.Config.Server.WorktreeIsolation = &wt
			notice = "Git worktree sandboxing enabled."
		case "off", "false", "no", "disable", "disabled":
			wt := false
			m.Config.Server.WorktreeIsolation = &wt
			notice = "Git worktree sandboxing disabled."
		default:
			return "", fmt.Errorf("expected 'on' or 'off'")
		}
	case "remote", "daemon", "server_url", "url":
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" {
			m.Config.Client.RemoteURL = "http://127.0.0.1:8080"
			notice = "Default remote daemon URL reset to http://127.0.0.1:8080"
		} else {
			m.Config.Client.RemoteURL = value
			notice = "Default remote daemon URL set to " + value
		}
	case "temp", "temperature":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.Temperature = nil
			notice = "Temperature reset to default"
		} else {
			var val float64
			if _, err := fmt.Sscanf(value, "%f", &val); err != nil || val < 0 {
				return "", fmt.Errorf("invalid temperature value; expected float >= 0.0 (e.g. 0.7)")
			}
			m.Config.Server.Options.Temperature = &val
			notice = fmt.Sprintf("Temperature set to %.2f", val)
		}
		m.syncProviderOptions()
	case "top_p", "topp":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.TopP = nil
			notice = "Top-p reset to default"
		} else {
			var val float64
			if _, err := fmt.Sscanf(value, "%f", &val); err != nil || val < 0 || val > 1.0 {
				return "", fmt.Errorf("invalid top_p value; expected float between 0.0 and 1.0 (e.g. 0.9)")
			}
			m.Config.Server.Options.TopP = &val
			notice = fmt.Sprintf("Top-p set to %.2f", val)
		}
		m.syncProviderOptions()
	case "top_k", "topk":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.TopK = nil
			notice = "Top-k reset to default"
		} else {
			var val int
			if _, err := fmt.Sscanf(value, "%d", &val); err != nil || val < 0 {
				return "", fmt.Errorf("invalid top_k value; expected integer >= 0 (e.g. 40)")
			}
			m.Config.Server.Options.TopK = &val
			notice = fmt.Sprintf("Top-k set to %d", val)
		}
		m.syncProviderOptions()
	case "min_p", "minp":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.MinP = nil
			notice = "Min-p reset to default"
		} else {
			var val float64
			if _, err := fmt.Sscanf(value, "%f", &val); err != nil || val < 0 || val > 1.0 {
				return "", fmt.Errorf("invalid min_p value; expected float between 0.0 and 1.0 (e.g. 0.05)")
			}
			m.Config.Server.Options.MinP = &val
			notice = fmt.Sprintf("Min-p set to %.2f", val)
		}
		m.syncProviderOptions()
	case "ctx", "num_ctx", "context", "context_size":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.NumCtx = nil
			notice = "Context size reset to default"
		} else {
			var val int
			if _, err := fmt.Sscanf(value, "%d", &val); err != nil || val <= 0 {
				return "", fmt.Errorf("invalid context size; expected integer > 0 (e.g. 16384)")
			}
			m.Config.Server.Options.NumCtx = &val
			notice = fmt.Sprintf("Context size set to %d tokens", val)
		}
		m.syncProviderOptions()
	case "max_tokens", "num_predict", "tokens":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.MaxTokens = nil
			notice = "Max tokens reset to default"
		} else {
			var val int
			if _, err := fmt.Sscanf(value, "%d", &val); err != nil || val <= 0 {
				return "", fmt.Errorf("invalid max_tokens value; expected integer > 0 (e.g. 2048)")
			}
			m.Config.Server.Options.MaxTokens = &val
			notice = fmt.Sprintf("Max tokens set to %d", val)
		}
		m.syncProviderOptions()
	case "penalty", "repeat_penalty", "repeatpenalty":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.RepeatPenalty = nil
			notice = "Repeat penalty reset to default"
		} else {
			var val float64
			if _, err := fmt.Sscanf(value, "%f", &val); err != nil || val < 0 {
				return "", fmt.Errorf("invalid repeat_penalty value; expected float >= 0.0 (e.g. 1.05)")
			}
			m.Config.Server.Options.RepeatPenalty = &val
			notice = fmt.Sprintf("Repeat penalty set to %.2f", val)
		}
		m.syncProviderOptions()
	case "last_n", "repeat_last_n", "repeatlastn":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.RepeatLastN = nil
			notice = "Repeat last N reset to default"
		} else {
			var val int
			if _, err := fmt.Sscanf(value, "%d", &val); err != nil || val < 0 {
				return "", fmt.Errorf("invalid repeat_last_n value; expected integer >= 0 (e.g. 128)")
			}
			m.Config.Server.Options.RepeatLastN = &val
			notice = fmt.Sprintf("Repeat last N set to %d tokens", val)
		}
		m.syncProviderOptions()
	case "freq", "freq_penalty", "frequency_penalty", "freqpenalty":
		if m.Config.Server.Options == nil {
			m.Config.Server.Options = &domain.ModelOptions{}
		}
		if strings.ToLower(value) == "default" || strings.ToLower(value) == "reset" || strings.ToLower(value) == "none" {
			m.Config.Server.Options.FrequencyPenalty = nil
			notice = "Frequency penalty reset to default"
		} else {
			var val float64
			if _, err := fmt.Sscanf(value, "%f", &val); err != nil || val < -2.0 || val > 2.0 {
				return "", fmt.Errorf("invalid frequency_penalty value; expected float between -2.0 and 2.0 (e.g. 0.15)")
			}
			m.Config.Server.Options.FrequencyPenalty = &val
			notice = fmt.Sprintf("Frequency penalty set to %.2f", val)
		}
		m.syncProviderOptions()
	case "sandbox", "sandbox_policy", "policy":
		pol := strings.ToLower(value)
		switch pol {
		case "default", "reset":
			m.Config.Server.SandboxPolicy = ""
			notice = "Sandbox policy reset to standard default"
		case string(domain.SandboxPolicyStrict), string(domain.SandboxPolicyStandard), string(domain.SandboxPolicyPermissive):
			m.Config.Server.SandboxPolicy = pol
			notice = fmt.Sprintf("Sandbox policy set to '%s'", pol)
		default:
			return "", fmt.Errorf("invalid sandbox policy; expected 'strict', 'standard', or 'permissive'")
		}
	case "signats", "signat", "emojis", "signat_steering":
		switch strings.ToLower(value) {
		case "on", "true", "yes", "enable":
			steering := true
			m.Config.Server.SignatSteering = &steering
			if m.Manager != nil {
				m.Manager.SignatSteering = true
			}
			notice = "Signat emoji steering enabled."
		case "off", "false", "no", "disable":
			steering := false
			m.Config.Server.SignatSteering = &steering
			if m.Manager != nil {
				m.Manager.SignatSteering = false
			}
			notice = "Signat emoji steering disabled."
		default:
			return "", fmt.Errorf("expected 'on' or 'off'")
		}
	case "telemetry", "ambient_telemetry":
		switch strings.ToLower(value) {
		case "on", "true", "yes", "enable":
			enabled := true
			m.Config.Server.AmbientTelemetry = &enabled
			if m.Manager != nil {
				m.Manager.AmbientTelemetry = true
			}
			notice = "Ambient environmental telemetry enabled."
		case "off", "false", "no", "disable":
			enabled := false
			m.Config.Server.AmbientTelemetry = &enabled
			if m.Manager != nil {
				m.Manager.AmbientTelemetry = false
			}
			notice = "Ambient environmental telemetry disabled."
		default:
			return "", fmt.Errorf("expected 'on' or 'off'")
		}
	default:
		return "", fmt.Errorf("unknown config key: %s", key)
	}

	isProject := true
	originKey := "server." + key
	switch key {
	case "bell", "bell_on_turn_complete":
		isProject = false
		originKey = "client.bell_on_turn_complete"
	case "pacing":
		isProject = false
		originKey = "client.natural_pacing"
	case "remote", "daemon", "server_url", "url":
		isProject = false
		originKey = "client.remote_url"
	case "key", "encryption_key", "encryption":
		isProject = false
		originKey = "server.encryption_key"
	case "model":
		originKey = "server.model"
	case "provider":
		originKey = "server.provider"
	case "endpoint":
		originKey = "server.endpoint"
	case "signats":
		originKey = "server.signat_steering"
	case "telemetry", "ambient_telemetry":
		originKey = "server.ambient_telemetry"
	case "workspace", "dir", "root", "workdir":
		originKey = "server.workspace_dir"
	case "worktree", "worktrees", "worktree_isolation":
		originKey = "server.worktree_isolation"
	case "sandbox", "sandbox_policy", "policy":
		originKey = "server.sandbox_policy"
	}
	m.Config.RecordOrigin(originKey, isProject)

	if m.Config.ReadOnly {
		notice = "Configuration updated in-memory only (saving disabled for external config)."
	} else if savedPath, err := m.Config.SaveScoped(isProject); err != nil {
		return "", fmt.Errorf("error saving config: %w", err)
	} else {
		notice += fmt.Sprintf(" (saved to %s)", savedPath)
	}

	return notice, nil
}

type SandboxCommand struct{}

func (c *SandboxCommand) Execute(m *Model, args []string) (tea.Model, tea.Cmd) {
	if m.Config == nil {
		m.Config = config.NewDefaultConfig()
	}
	if m.Config.Server == nil {
		m.Config.Server = &config.ServerConfig{}
	}

	if len(args) == 0 {
		var s strings.Builder
		curPolicy := m.Config.GetSandboxPolicy()
		if curPolicy == "" {
			curPolicy = string(domain.SandboxPolicyStandard)
		}

		s.WriteString("--- 🛡️ Please Sandbox Security Perimeter ---\n\n")
		s.WriteString(fmt.Sprintf("Active Sandbox Policy: %s\n\n", strings.ToUpper(curPolicy)))

		switch curPolicy {
		case string(domain.SandboxPolicyStrict):
			s.WriteString("Tier: STRICT [🔒]\n")
			s.WriteString("  • Complete read-only safety; zero workspace mutations or shell execution permitted.\n")
			s.WriteString("  • Active categories: Sensory (read-only discovery tools).\n\n")
		case string(domain.SandboxPolicyPermissive):
			s.WriteString("Tier: PERMISSIVE [⚠️]\n")
			s.WriteString("  • Full compute capability with interactive consent gates.\n")
			s.WriteString("  • Raw shell execution enabled; every execution requires operator confirmation.\n")
			s.WriteString("  • Active categories: Sensory, Mutate, and Execute.\n\n")
		case string(domain.SandboxPolicyStandard):
			fallthrough
		default:
			s.WriteString("Tier: STANDARD [🛡️] (Default)\n")
			s.WriteString("  • Safe workspace editing permitted; host compute / raw shell execution blocked.\n")
			s.WriteString("  • Active categories: Sensory and Mutate (file edits/writes).\n\n")
		}

		s.WriteString("Available Policy Modes:\n")
		s.WriteString("  /sandbox strict       Demote to read-only inspection (drops edits & shell)\n")
		s.WriteString("  /sandbox standard     Restore safe workspace edits (blocks raw shell)\n")
		s.WriteString("  /sandbox permissive   Enable host command execution with mandatory consent\n\n")

		s.WriteString("Active Permitted Tools:\n")
		if m.Manager != nil && m.Manager.Registry != nil {
			activeTools := m.Manager.Registry.GetToolsForPolicy(curPolicy)
			for _, t := range activeTools {
				interactiveBadge := ""
				if t.Interactive {
					interactiveBadge = " [consent required]"
				}
				s.WriteString(fmt.Sprintf("  • %-18s (%-7s)%s - %s\n", t.Name, t.Category, interactiveBadge, t.Description))
			}
		}

		m.ensureViewStack()
		m.ViewStack.Push(NewTextViewLayer(m, "sandbox", "Sandbox Security Perimeter", s.String(), ""))
		return m, nil
	}

	targetPolicy := strings.ToLower(strings.TrimSpace(args[0]))
	switch targetPolicy {
	case string(domain.SandboxPolicyStrict), string(domain.SandboxPolicyStandard), string(domain.SandboxPolicyPermissive):
		m.Config.Server.SandboxPolicy = targetPolicy
		m.Notification = fmt.Sprintf("Sandbox policy switched to %s", strings.ToUpper(targetPolicy))
		m.Config.RecordOrigin("server.sandbox_policy", true)
		if !m.Config.ReadOnly {
			if savedPath, err := m.Config.SaveScoped(true); err == nil {
				m.Notification += fmt.Sprintf(" (saved to %s)", savedPath)
			}
		}
		if m.ViewStack != nil && m.ViewStack.Top() != nil && m.ViewStack.Top().Name() == "sandbox" {
			m.ViewStack.Pop()
			return c.Execute(m, nil)
		}
		return m, nil
	case "default", "reset":
		m.Config.Server.SandboxPolicy = ""
		m.Notification = "Sandbox policy reset to standard default"
		m.Config.RecordOrigin("server.sandbox_policy", true)
		if !m.Config.ReadOnly {
			if savedPath, err := m.Config.SaveScoped(true); err == nil {
				m.Notification += fmt.Sprintf(" (saved to %s)", savedPath)
			}
		}
		return m, nil
	default:
		m.Notification = fmt.Sprintf("Unknown sandbox policy %q. Expected 'strict', 'standard', or 'permissive'", targetPolicy)
		return m, nil
	}
}

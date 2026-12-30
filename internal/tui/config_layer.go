package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type configFieldKind int

const (
	fieldText configFieldKind = iota
	fieldSecret
	fieldToggle
	fieldEnum
)

type configField struct {
	Section     string
	Key         string
	Label       string
	Description string
	OriginKey   string
	Kind        configFieldKind
	Options     []string
	DefaultHint string
}

func defaultConfigFields() []configField {
	return []configField{
		// Server / Engine Backend
		{
			Section:     "Server / Engine Backend",
			Key:         "model",
			Label:       "Model",
			Description: "Active LLM model identifier (e.g. gemma4:26b-mlx, qwen3.8:27b).",
			OriginKey:   "server.model",
			Kind:        fieldText,
			DefaultHint: "model name",
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "endpoint",
			Label:       "Endpoint",
			Description: "Provider API base URL.",
			OriginKey:   "server.endpoint",
			Kind:        fieldText,
			DefaultHint: "http://localhost:11434",
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "workspace",
			Label:       "Workspace",
			Description: "Workspace directory root for tools ('default' resets to current dir).",
			OriginKey:   "server.workspace_dir",
			Kind:        fieldText,
			DefaultHint: "path or 'default'",
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "key",
			Label:       "Encryption Key",
			Description: "AES-256-GCM vault key stored globally only ('default' or empty clears).",
			OriginKey:   "server.encryption_key",
			Kind:        fieldSecret,
			DefaultHint: "secret or 'default' to clear",
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "sandbox",
			Label:       "Sandbox Policy",
			Description: "Security containment tier enforced at tool dispatch.",
			OriginKey:   "server.sandbox_policy",
			Kind:        fieldEnum,
			Options:     []string{string(domain.SandboxPolicyStrict), string(domain.SandboxPolicyStandard), string(domain.SandboxPolicyPermissive)},
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "worktree",
			Label:       "Worktree Isolation",
			Description: "Isolate named sessions in out-of-tree Git worktrees.",
			OriginKey:   "server.worktree_isolation",
			Kind:        fieldToggle,
			Options:     []string{"on", "off"},
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "signats",
			Label:       "Signat Steering",
			Description: "Enable emoji turn signature steering in Genesis prompt.",
			OriginKey:   "server.signat_steering",
			Kind:        fieldToggle,
			Options:     []string{"on", "off"},
		},
		{
			Section:     "Server / Engine Backend",
			Key:         "telemetry",
			Label:       "Ambient Telemetry",
			Description: "Attach bounded <ADDITIONAL_METADATA> XML envelope on active user turn.",
			OriginKey:   "server.ambient_telemetry",
			Kind:        fieldToggle,
			Options:     []string{"on", "off"},
		},

		// Inference Parameters
		{
			Section:     "Inference Parameters",
			Key:         "temp",
			Label:       "Temperature",
			Description: "Sampling temperature >= 0.0 ('default' to unset).",
			OriginKey:   "server.temp",
			Kind:        fieldText,
			DefaultHint: "e.g. 0.7 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "top_p",
			Label:       "Top P",
			Description: "Nucleus sampling probability in [0.0, 1.0] ('default' to unset).",
			OriginKey:   "server.top_p",
			Kind:        fieldText,
			DefaultHint: "e.g. 0.9 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "top_k",
			Label:       "Top K",
			Description: "Top-K token cutoff integer >= 0 ('default' to unset).",
			OriginKey:   "server.top_k",
			Kind:        fieldText,
			DefaultHint: "e.g. 40 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "min_p",
			Label:       "Min P",
			Description: "Min-P sampling threshold in [0.0, 1.0] ('default' to unset).",
			OriginKey:   "server.min_p",
			Kind:        fieldText,
			DefaultHint: "e.g. 0.05 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "ctx",
			Label:       "Context Size",
			Description: "Context window size in tokens > 0 ('default' to unset).",
			OriginKey:   "server.ctx",
			Kind:        fieldText,
			DefaultHint: "e.g. 16384 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "max_tokens",
			Label:       "Max Tokens",
			Description: "Maximum generation tokens > 0 ('default' to unset).",
			OriginKey:   "server.max_tokens",
			Kind:        fieldText,
			DefaultHint: "e.g. 4096 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "penalty",
			Label:       "Repeat Penalty",
			Description: "Repetition penalty float >= 0.0 ('default' to unset).",
			OriginKey:   "server.penalty",
			Kind:        fieldText,
			DefaultHint: "e.g. 1.05 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "last_n",
			Label:       "Repeat Last N",
			Description: "Repeat penalty lookback tokens >= 0 ('default' to unset).",
			OriginKey:   "server.last_n",
			Kind:        fieldText,
			DefaultHint: "e.g. 128 or 'default'",
		},
		{
			Section:     "Inference Parameters",
			Key:         "freq",
			Label:       "Freq Penalty",
			Description: "Frequency penalty in [-2.0, 2.0] ('default' to unset).",
			OriginKey:   "server.freq",
			Kind:        fieldText,
			DefaultHint: "e.g. 0.15 or 'default'",
		},

		// Client / TUI Preferences
		{
			Section:     "Client / TUI Preferences",
			Key:         "pacing",
			Label:       "Natural Pacing",
			Description: "Punctuation-sensitive reading cadence for streamed replies.",
			OriginKey:   "client.natural_pacing",
			Kind:        fieldToggle,
			Options:     []string{"on", "off"},
		},
		{
			Section:     "Client / TUI Preferences",
			Key:         "bell",
			Label:       "Terminal Bell",
			Description: "Emit ASCII 0x07 (\\a) when attention or consent is needed.",
			OriginKey:   "client.bell_on_turn_complete",
			Kind:        fieldToggle,
			Options:     []string{"on", "off"},
		},
		{
			Section:     "Client / TUI Preferences",
			Key:         "remote",
			Label:       "Remote Daemon",
			Description: "Default remote Please daemon URL ('default' resets to localhost:8080).",
			OriginKey:   "client.remote_url",
			Kind:        fieldText,
			DefaultHint: "http://127.0.0.1:8080 or 'default'",
		},
	}
}

// ConfigLayer is an interactive ViewStack layer for browsing and editing settings.
type ConfigLayer struct {
	m      *Model
	fields []configField
	cursor int
	offset int
}

// NewConfigLayer creates a new interactive configuration screen anchored to m.
func NewConfigLayer(m *Model) *ConfigLayer {
	layer := &ConfigLayer{
		m:      m,
		fields: defaultConfigFields(),
	}
	if m != nil {
		m.ViewportOverride = layer.RenderSummary()
	}
	return layer
}

func (l *ConfigLayer) setModel(m *Model) {
	l.m = m
}

func (l *ConfigLayer) Name() string {
	return "config"
}

func (l *ConfigLayer) IsOverlay() bool {
	return false
}

func (l *ConfigLayer) refreshOverride() {
	if l.m != nil {
		l.m.ViewportOverride = l.RenderSummary()
	}
}

func (l *ConfigLayer) fieldRawValue(f configField) string {
	if l.m == nil || l.m.Config == nil {
		return ""
	}
	srv := l.m.Config.Server
	if srv == nil {
		srv = &config.ServerConfig{}
	}
	cli := l.m.Config.Client
	if cli == nil {
		cli = &config.ClientConfig{}
	}
	opts := srv.Options

	switch f.Key {
	case "model":
		return srv.Model
	case "endpoint":
		return srv.Endpoint
	case "workspace":
		return srv.WorkspaceDir
	case "key":
		// Never expose plaintext secrets in editor prefill.
		return ""
	case "sandbox":
		if srv.SandboxPolicy == "" {
			return string(domain.SandboxPolicyStandard)
		}
		return strings.ToLower(srv.SandboxPolicy)
	case "worktree":
		if l.m.Config.EnableWorktreeIsolation() {
			return "on"
		}
		return "off"
	case "signats":
		if l.m.Config.EnableSignatSteering() {
			return "on"
		}
		return "off"
	case "telemetry":
		if l.m.Config.EnableAmbientTelemetry() {
			return "on"
		}
		return "off"
	case "temp":
		if opts != nil && opts.Temperature != nil {
			return fmt.Sprintf("%.2f", *opts.Temperature)
		}
	case "top_p":
		if opts != nil && opts.TopP != nil {
			return fmt.Sprintf("%.2f", *opts.TopP)
		}
	case "top_k":
		if opts != nil && opts.TopK != nil {
			return fmt.Sprintf("%d", *opts.TopK)
		}
	case "min_p":
		if opts != nil && opts.MinP != nil {
			return fmt.Sprintf("%.2f", *opts.MinP)
		}
	case "ctx":
		if opts != nil && opts.NumCtx != nil {
			return fmt.Sprintf("%d", *opts.NumCtx)
		}
	case "max_tokens":
		if opts != nil && opts.MaxTokens != nil {
			return fmt.Sprintf("%d", *opts.MaxTokens)
		}
	case "penalty":
		if opts != nil && opts.RepeatPenalty != nil {
			return fmt.Sprintf("%.2f", *opts.RepeatPenalty)
		}
	case "last_n":
		if opts != nil && opts.RepeatLastN != nil {
			return fmt.Sprintf("%d", *opts.RepeatLastN)
		}
	case "freq":
		if opts != nil && opts.FrequencyPenalty != nil {
			return fmt.Sprintf("%.2f", *opts.FrequencyPenalty)
		}
	case "pacing":
		if l.m.Config.EnableNaturalPacing() {
			return "on"
		}
		return "off"
	case "bell":
		if l.m.Config.EnableBellOnTurnComplete() {
			return "on"
		}
		return "off"
	case "remote":
		return cli.RemoteURL
	}
	return ""
}

func (l *ConfigLayer) fieldDisplayValue(f configField) string {
	if l.m == nil || l.m.Config == nil {
		return "(default)"
	}
	srv := l.m.Config.Server
	if srv == nil {
		srv = &config.ServerConfig{}
	}
	cli := l.m.Config.Client
	if cli == nil {
		cli = &config.ClientConfig{}
	}
	opts := srv.Options

	switch f.Key {
	case "model":
		if srv.Model == "" {
			return "(default)"
		}
		return srv.Model
	case "endpoint":
		if srv.Endpoint == "" {
			return "(default)"
		}
		return srv.Endpoint
	case "workspace":
		if srv.WorkspaceDir == "" {
			return "(current directory)"
		}
		return srv.WorkspaceDir
	case "key":
		if srv.EncryptionKey != "" {
			return "•••••••• (configured)"
		}
		return "(disabled)"
	case "sandbox":
		if srv.SandboxPolicy == "" {
			return "standard (default)"
		}
		return srv.SandboxPolicy
	case "worktree":
		if l.m.Config.EnableWorktreeIsolation() {
			return "enabled"
		}
		return "disabled"
	case "signats":
		if l.m.Config.EnableSignatSteering() {
			return "enabled (layered Genesis prompt steering)"
		}
		return "disabled (pure prompt, silent metadata derivation)"
	case "telemetry":
		if l.m.Config.EnableAmbientTelemetry() {
			return "enabled (bounded XML leaf envelope)"
		}
		return "disabled (pure human turns)"
	case "temp":
		if opts != nil && opts.Temperature != nil {
			return fmt.Sprintf("%.2f", *opts.Temperature)
		}
		return "(default)"
	case "top_p":
		if opts != nil && opts.TopP != nil {
			return fmt.Sprintf("%.2f", *opts.TopP)
		}
		return "(default)"
	case "top_k":
		if opts != nil && opts.TopK != nil {
			return fmt.Sprintf("%d", *opts.TopK)
		}
		return "(default)"
	case "min_p":
		if opts != nil && opts.MinP != nil {
			return fmt.Sprintf("%.2f", *opts.MinP)
		}
		return "(default)"
	case "ctx":
		if opts != nil && opts.NumCtx != nil {
			return fmt.Sprintf("%d tokens", *opts.NumCtx)
		}
		return "(default)"
	case "max_tokens":
		if opts != nil && opts.MaxTokens != nil {
			return fmt.Sprintf("%d tokens", *opts.MaxTokens)
		}
		return "(default)"
	case "penalty":
		if opts != nil && opts.RepeatPenalty != nil {
			return fmt.Sprintf("%.2f", *opts.RepeatPenalty)
		}
		return "(default)"
	case "last_n":
		if opts != nil && opts.RepeatLastN != nil {
			return fmt.Sprintf("%d tokens", *opts.RepeatLastN)
		}
		return "(default)"
	case "freq":
		if opts != nil && opts.FrequencyPenalty != nil {
			return fmt.Sprintf("%.2f", *opts.FrequencyPenalty)
		}
		return "(default)"
	case "pacing":
		if l.m.Config.EnableNaturalPacing() {
			return "enabled (natural reading pace)"
		}
		return "disabled"
	case "bell":
		if l.m.Config.EnableBellOnTurnComplete() {
			return "enabled (ASCII 0x07 / \\a)"
		}
		return "disabled"
	case "remote":
		if cli.RemoteURL == "" {
			return "http://127.0.0.1:8080 (default)"
		}
		return cli.RemoteURL
	}
	return "(default)"
}

func (l *ConfigLayer) originBadge(f configField) string {
	if l.m == nil || l.m.Config == nil {
		return ""
	}
	return l.m.Config.OriginBadge(f.OriginKey)
}

func (l *ConfigLayer) renderHeaderLines() []string {
	var lines []string
	if l.m == nil || l.m.Config == nil {
		return lines
	}
	sessionStr := "Standalone (Local Embedded Engine)"
	if l.m.RemoteURL != "" {
		sessionStr = fmt.Sprintf("Connected (%s 🟢)", l.m.RemoteURL)
	}
	lines = append(lines, fmt.Sprintf("  Active Session:  %s", sessionStr))
	if l.m.Config.IsWorkspaceActive() {
		wsFile := filepath.Join(l.m.Config.WorkspaceRoot, ".please", "config.json")
		lines = append(lines, fmt.Sprintf("  Active Scope:    Workspace (%s)", l.m.Config.WorkspaceRoot))
		lines = append(lines, fmt.Sprintf("  Workspace File:  %s", wsFile))
		if gDir, err := config.GetGlobalPleaseDir(); err == nil {
			lines = append(lines, fmt.Sprintf("  Global File:     %s", filepath.Join(gDir, "config.json")))
		}
	} else if gDir, err := config.GetGlobalPleaseDir(); err == nil {
		lines = append(lines, "  Active Scope:    Global Anchor (~/.please)")
		lines = append(lines, fmt.Sprintf("  Global File:     %s", filepath.Join(gDir, "config.json")))
	}
	srv := l.m.Config.Server
	if srv != nil && srv.VaultPath != "" {
		storageType := srv.StorageType
		if storageType == "" {
			storageType = "sqlite"
		}
		lines = append(lines, fmt.Sprintf("  Vault:           %s (%s) %s", srv.VaultPath, storageType, l.m.Config.OriginBadge("server.vault_path")))
	}
	if srv != nil && srv.AuthToken != "" {
		lines = append(lines, "  Authentication:  enabled (Bearer token active)")
	}
	cli := l.m.Config.Client
	if cli != nil && cli.AuthToken != "" {
		lines = append(lines, "  Client Token:    •••••••• (configured)")
	}
	if l.m.Config.ReadOnly {
		lines = append(lines, "  Persistence:     read-only external config (in-memory edits only)")
	}
	return lines
}

// RenderSummary returns a plain-text summary of all configuration fields and origins.
func (l *ConfigLayer) RenderSummary() string {
	var s strings.Builder
	for _, line := range l.renderHeaderLines() {
		s.WriteString(line)
		s.WriteByte('\n')
	}
	lastSection := ""
	for _, f := range l.fields {
		if f.Section != lastSection {
			lastSection = f.Section
			fmt.Fprintf(&s, "\n  [ %s ]\n", f.Section)
		}
		badge := l.originBadge(f)
		fmt.Fprintf(&s, "    %-18s %-42s %s\n", f.Label+":", l.fieldDisplayValue(f), badge)
	}
	return s.String()
}

func (l *ConfigLayer) buildRows() (rows []string, cursorRow int) {
	rows = append(rows, l.renderHeaderLines()...)
	lastSection := ""
	for i, f := range l.fields {
		if f.Section != lastSection {
			lastSection = f.Section
			rows = append(rows, "")
			rows = append(rows, memScopeStyle.Render(fmt.Sprintf("  [ %s ]", f.Section)))
		}
		displayVal := l.fieldDisplayValue(f)
		badge := l.originBadge(f)
		plain := fmt.Sprintf("  %-17s %-36s %s", f.Label, displayVal, badge)
		if i == l.cursor {
			cursorRow = len(rows)
			rows = append(rows, memCursorRowStyle.Render("▸ "+plain))
		} else {
			rows = append(rows, "  "+plain)
		}
	}
	return rows, cursorRow
}

func (l *ConfigLayer) View(width, height int) string {
	if width <= 0 && l.m != nil && l.m.Width > 0 {
		width = l.m.Width
	}
	if height <= 0 && l.m != nil && l.m.Height > 0 {
		height = l.m.Height
	}
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}

	var s strings.Builder
	s.WriteString(titleStyle.Render(" PLEASE - Configuration "))
	s.WriteString("\n\n")

	notifLines := 0
	if l.m != nil && l.m.Notification != "" {
		notif := l.m.Notification
		if width > 8 && lipgloss.Width(notif) > width-8 {
			runes := []rune(notif)
			if len(runes) > width-8 {
				notif = string(runes[:width-11]) + "..."
			}
		}
		s.WriteString(markStyle.Render("! "+notif+" !") + "\n\n")
		notifLines = 2
	}

	boxInnerHeight := height - 6 - notifLines
	if boxInnerHeight < 5 {
		boxInnerHeight = 5
	}
	innerWidth := width - 4
	if innerWidth < 20 {
		innerWidth = 20
	}

	rows, cursorRow := l.buildRows()
	if cursorRow < l.offset {
		l.offset = cursorRow
	} else if cursorRow >= l.offset+boxInnerHeight {
		l.offset = cursorRow - boxInnerHeight + 1
	}
	if l.offset < 0 {
		l.offset = 0
	}
	maxOffset := len(rows) - boxInnerHeight
	if maxOffset < 0 {
		maxOffset = 0
	}
	if l.offset > maxOffset {
		l.offset = maxOffset
	}

	end := l.offset + boxInnerHeight
	if end > len(rows) {
		end = len(rows)
	}
	visible := rows[l.offset:end]
	// Pad to keep the box height steady
	for len(visible) < boxInnerHeight {
		visible = append(visible, "")
	}
	// Trim any overly long line to innerWidth so it never soft-wraps the frame
	for i, line := range visible {
		if lipgloss.Width(line) > innerWidth {
			visible[i] = truncateVisualWidth(line, innerWidth)
		}
	}

	content := strings.Join(visible, "\n")
	s.WriteString(historyBoxStyle.Width(width - 2).Render(content))

	footerText := "↑/↓ or j/k: move • enter/space: edit • g/G: top/bottom • esc/q: chat"
	if l.m != nil {
		s.WriteString("\n\n" + l.m.renderFooterHelp(footerText))
	} else {
		s.WriteString("\n\n" + helpStyle.Render(footerText))
	}
	return s.String()
}

func truncateVisualWidth(s string, maxW int) string {
	if maxW <= 3 || lipgloss.Width(s) <= maxW {
		return s
	}
	var out strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > maxW-3 {
			out.WriteString("...")
			break
		}
		out.WriteRune(r)
		w += rw
	}
	return out.String()
}

func (l *ConfigLayer) Update(msg tea.Msg) (tea.Cmd, bool) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil, false
	}

	n := len(l.fields)
	if n == 0 {
		return nil, false
	}

	switch keyMsg.String() {
	case "esc", "q":
		if l.m != nil {
			l.m.ViewportOverride = ""
			l.m.updateViewportContent()
			if l.m.ViewStack != nil && l.m.ViewStack.Top() == l {
				l.m.ViewStack.Pop()
			}
		}
		return nil, true
	case "j", "down":
		if l.cursor < n-1 {
			l.cursor++
		}
		return nil, true
	case "k", "up":
		if l.cursor > 0 {
			l.cursor--
		}
		return nil, true
	case "g", "home":
		l.cursor = 0
		return nil, true
	case "G", "end":
		l.cursor = n - 1
		return nil, true
	case "pgdown", "ctrl+d":
		l.cursor += 6
		if l.cursor >= n {
			l.cursor = n - 1
		}
		return nil, true
	case "pgup", "ctrl+u":
		l.cursor -= 6
		if l.cursor < 0 {
			l.cursor = 0
		}
		return nil, true
	case "enter", " ":
		if l.m != nil && l.m.ViewStack != nil {
			field := l.fields[l.cursor]
			overlay := NewConfigEditOverlay(l.m, l, field)
			l.m.ViewStack.Push(overlay)
			return textinput.Blink, true
		}
		return nil, true
	}

	// Consume all other keystrokes to preserve ADR-017 focus isolation
	return nil, true
}

// ConfigEditOverlay is a modal dialog overlay for editing a single ConfigLayer setting.
type ConfigEditOverlay struct {
	m            *Model
	parent       *ConfigLayer
	field        configField
	input        textinput.Model
	optionCursor int
	errMsg       string
}

// NewConfigEditOverlay creates a focused modal editor for field over parent.
func NewConfigEditOverlay(m *Model, parent *ConfigLayer, field configField) *ConfigEditOverlay {
	ov := &ConfigEditOverlay{
		m:      m,
		parent: parent,
		field:  field,
	}

	currentVal := ""
	if parent != nil {
		currentVal = parent.fieldRawValue(field)
	}

	if field.Kind == fieldToggle || field.Kind == fieldEnum {
		for i, opt := range field.Options {
			if strings.EqualFold(opt, currentVal) {
				ov.optionCursor = i
				break
			}
		}
		return ov
	}

	ti := textinput.New()
	ti.Focus()
	ti.Placeholder = field.DefaultHint
	ti.CharLimit = 256
	if field.Kind == fieldSecret {
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '•'
		ti.SetValue("")
	} else {
		ti.SetValue(currentVal)
		ti.CursorEnd()
	}
	ov.input = ti
	return ov
}

func (o *ConfigEditOverlay) setModel(m *Model) {
	o.m = m
}

func (o *ConfigEditOverlay) Name() string {
	return "config_edit"
}

func (o *ConfigEditOverlay) IsOverlay() bool {
	return true
}

func (o *ConfigEditOverlay) View(width, height int) string {
	if width <= 0 && o.m != nil && o.m.Width > 0 {
		width = o.m.Width
	}
	if height <= 0 && o.m != nil && o.m.Height > 0 {
		height = o.m.Height
	}
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}

	var body strings.Builder
	body.WriteString(memKeyStyle.Render("Edit Setting: "+o.field.Label) + "\n")
	if o.field.Description != "" {
		body.WriteString(memDimStyle.Render(o.field.Description) + "\n")
	}
	body.WriteString("\n")

	if o.field.Kind == fieldToggle || o.field.Kind == fieldEnum {
		for i, opt := range o.field.Options {
			if i == o.optionCursor {
				body.WriteString(memCursorRowStyle.Render("▸ "+opt) + "\n")
			} else {
				body.WriteString("  " + opt + "\n")
			}
		}
	} else {
		body.WriteString(o.input.View() + "\n")
		if o.field.Kind == fieldSecret {
			body.WriteString(memDimStyle.Render("(leave blank or type 'default' to clear)") + "\n")
		} else {
			body.WriteString(memDimStyle.Render("(type 'default' to reset)") + "\n")
		}
	}

	if o.errMsg != "" {
		body.WriteString("\n" + warningStyle.Render("Error: "+o.errMsg) + "\n")
	}

	body.WriteString("\n" + helpStyle.Render("enter: save • esc: cancel"))

	boxWidth := width - 8
	if boxWidth > 72 {
		boxWidth = 72
	}
	if boxWidth < 30 {
		boxWidth = 30
	}

	modal := memCardBoxStyle.Width(boxWidth).Render(body.String())

	// Render a compact context header + the modal centered vertically within terminal height
	header := titleStyle.Render(" PLEASE - Configuration ") + "\n\n"
	modalLines := strings.Count(modal, "\n") + 1
	topPad := (height - 4 - modalLines) / 2
	if topPad < 0 {
		topPad = 0
	}
	leftPad := (width - lipgloss.Width(strings.Split(modal, "\n")[0])) / 2
	if leftPad < 0 {
		leftPad = 0
	}
	padStr := strings.Repeat(" ", leftPad)
	var centered strings.Builder
	for _, line := range strings.Split(modal, "\n") {
		centered.WriteString(padStr + line + "\n")
	}
	return header + strings.Repeat("\n", topPad) + strings.TrimSuffix(centered.String(), "\n")
}

func (o *ConfigEditOverlay) Update(msg tea.Msg) (tea.Cmd, bool) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil, false
	}

	switch keyMsg.String() {
	case "esc":
		if o.m != nil && o.m.ViewStack != nil && o.m.ViewStack.Top() == o {
			o.m.ViewStack.Pop()
		}
		return nil, true

	case "enter":
		var newVal string
		if o.field.Kind == fieldToggle || o.field.Kind == fieldEnum {
			if o.optionCursor >= 0 && o.optionCursor < len(o.field.Options) {
				newVal = o.field.Options[o.optionCursor]
			}
		} else {
			newVal = o.input.Value()
		}

		if o.m != nil {
			notice, err := applyConfigField(o.m, o.field.Key, newVal)
			if err != nil {
				o.errMsg = err.Error()
				return nil, true
			}
			o.m.Notification = notice
			if o.parent != nil {
				o.parent.refreshOverride()
			}
			if o.m.ViewStack != nil && o.m.ViewStack.Top() == o {
				o.m.ViewStack.Pop()
			}
		}
		return nil, true
	}

	if o.field.Kind == fieldToggle || o.field.Kind == fieldEnum {
		switch keyMsg.String() {
		case "j", "down":
			if o.optionCursor < len(o.field.Options)-1 {
				o.optionCursor++
			}
		case "k", "up":
			if o.optionCursor > 0 {
				o.optionCursor--
			}
		}
		return nil, true
	}

	var cmd tea.Cmd
	o.input, cmd = o.input.Update(keyMsg)
	return cmd, true
}

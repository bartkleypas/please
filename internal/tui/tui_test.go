package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/server"
	"github.com/bartkleypas/please/internal/storage"
	"github.com/bartkleypas/please/internal/tools"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "please-tui-test-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)
	_ = os.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	os.Exit(m.Run())
}

func TestUpdateStateTransitions(t *testing.T) {
	// 1. Setup dependencies
	tmpDir, err := os.MkdirTemp("", "please-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.jsonl")

	storage := storage.NewJSONLStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Hello world",
	}

	// 2. Initialize Model
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// Ensure we start in SetupMode if graph is empty
	if !m.SetupMode {
		t.Error("Expected model to start in SetupMode for empty graph")
	}

	// 3. Simulate System Prompt input
	m.TextInput.SetValue("You are a helpful assistant")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.SetupMode {
		t.Error("Expected model to exit SetupMode after system prompt")
	}
	if m.CurrentID == "" {
		t.Error("Expected CurrentID to be set after system prompt")
	}

	// 4. Simulate User Message input
	m.TextInput.SetValue("Hi there")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if !m.IsThinking {
		t.Error("Expected model to be in IsThinking state after user input")
	}

	// 5. Simulate LLM Stream Message
	m, _ = updateModel(m, llmStreamMsg{content: "Hello", parentID: m.CurrentID})

	if !m.IsThinking {
		t.Error("Expected IsThinking to be true during streaming")
	}
	if m.CurrentStreamingContent != "Hello" {
		t.Errorf("Expected CurrentStreamingContent to be 'Hello', got '%s'", m.CurrentStreamingContent)
	}

	// 6. Simulate LLM Stream Finished
	m, _ = updateModel(m, llmStreamFinishedMsg{parentID: m.CurrentID})

	if m.IsThinking {
		t.Error("Expected IsThinking to be false after stream finished")
	}
	if m.CurrentStreamingContent != "" {
		t.Error("Expected CurrentStreamingContent to be cleared after finish")
	}
}

func TestThoughtStreaming(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "please-test-thought")
	defer os.RemoveAll(tmpDir)
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Setup - Create root node
	m.TextInput.SetValue("System prompt")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	// 2. User Message
	m.TextInput.SetValue("Hello")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	userID := m.CurrentID

	// 3. Thought stream
	m, _ = updateModel(m, llmThoughtStreamMsg{thought: "Thinking...", parentID: userID})
	if m.CurrentStreamingThought != "Thinking..." {
		t.Errorf("Expected streaming thought 'Thinking...', got '%s'", m.CurrentStreamingThought)
	}

	// 4. Content stream
	m, _ = updateModel(m, llmStreamMsg{content: "Hi!", parentID: userID})
	if m.CurrentStreamingContent != "Hi!" {
		t.Errorf("Expected streaming content 'Hi!', got '%s'", m.CurrentStreamingContent)
	}

	// 5. Finish stream
	m, _ = updateModel(m, llmStreamFinishedMsg{parentID: userID})

	// 6. Verify persistence in the Assistant Node
	// The path should now be: User -> Assistant (containing Thought)
	finalNode, _ := m.Manager.GetNode(m.CurrentID)

	if finalNode.Thought != "Thinking..." {
		t.Errorf("Expected saved thought 'Thinking...', got '%s'", finalNode.Thought)
	}

	if finalNode.Content != "Hi!" {
		t.Errorf("Expected saved content 'Hi!', got '%s'", finalNode.Content)
	}
}

func TestHandleCommand(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	storage := storage.NewJSONLStorage(":memory:", "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	tests := []struct {
		input    string
		handled  bool
		expected string // Expected notification or state change hint
	}{
		{"hello", false, ""},
		{"/unknown", true, "Unknown command: /unknown"},
		{"/persona", true, ""}, // Persona setup mode triggered
		{"/audit", true, "Audit Mode enabled: Internal nodes visible."},
	}

	for _, tt := range tests {
		newM, _, handled := m.HandleCommand(tt.input)
		if handled != tt.handled {
			t.Errorf("input %s: expected handled %v, got %v", tt.input, tt.handled, handled)
		}

		resModel := newM.(*Model)
		if tt.handled && tt.expected != "" && resModel.Notification != tt.expected {
			t.Errorf("input %s: expected notification %s, got %s", tt.input, tt.expected, resModel.Notification)
		}

		if tt.input == "/persona" && !resModel.PersonaSetupMode {
			t.Errorf("input %s: expected PersonaSetupMode to be true", tt.input)
		}

		if tt.input == "/audit" && !resModel.AuditMode {
			t.Errorf("input %s: expected AuditMode to be true", tt.input)
		}
	}
}

// Helper to handle the (tea.Model, tea.Cmd) return from Update
func updateModel(m Model, msg tea.Msg) (Model, tea.Cmd) {
	// Our Update returns (tea.Model, tea.Cmd), but we want the concrete Model
	newModel, cmd := m.Update(msg)
	return *newModel.(*Model), cmd
}

func TestNaturalPacing(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "please-test-pacing")
	defer os.RemoveAll(tmpDir)
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := true
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Exit setup mode
	m.TextInput.SetValue("System prompt")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	// 2. User input
	m.TextInput.SetValue("Paced request")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	userID := m.CurrentID

	// 3. Stream paced chunk: "A. B"
	m, _ = updateModel(m, llmStreamMsg{content: "A. B", parentID: userID})

	if m.CurrentStreamingContent != "" {
		t.Errorf("Expected CurrentStreamingContent to be empty initially due to pacing, got '%s'", m.CurrentStreamingContent)
	}
	if !m.PacingActive {
		t.Error("Expected PacingActive to be true")
	}
	if string(m.PacingBuffer) != "A. B" {
		t.Errorf("Expected PacingBuffer to contain 'A. B', got '%s'", string(m.PacingBuffer))
	}

	// 4. Pop first character ('A')
	m, _ = updateModel(m, pacingTickMsg{})
	if m.CurrentStreamingContent != "A" {
		t.Errorf("Expected CurrentStreamingContent to be 'A', got '%s'", m.CurrentStreamingContent)
	}

	// 5. Pop second character ('.')
	m, _ = updateModel(m, pacingTickMsg{})
	if m.CurrentStreamingContent != "A." {
		t.Errorf("Expected CurrentStreamingContent to be 'A.', got '%s'", m.CurrentStreamingContent)
	}

	// 6. Test Skip pacing mid-stream
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.CurrentStreamingContent != "A. B" {
		t.Errorf("Expected CurrentStreamingContent to be fully flushed to 'A. B', got '%s'", m.CurrentStreamingContent)
	}
	if m.PacingActive {
		t.Error("Expected PacingActive to be false after skip")
	}
}

func TestToolExecutionErrorRetention(t *testing.T) {
	// 1. Setup dependencies
	tmpDir, err := os.MkdirTemp("", "please-test-tool-err")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatal(err)
	}
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}

	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// Register a tool that fails
	m.Manager.Registry.Register(tools.Tool{
		Name:        "fail_tool",
		Description: "A tool that returns an error and some output",
		Parameters:  nil,
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			return "some partial output here", fmt.Errorf("something went wrong")
		},
	})

	// Create user node to seed the turn
	userNode, err := m.Manager.CreateNode("", domain.RoleUser, "trigger fail_tool", false)
	if err != nil {
		t.Fatal(err)
	}

	lhp, ok := m.Provider.(*engine.LocalHarnessProvider)
	if !ok {
		t.Fatalf("expected LocalHarnessProvider, got %T", m.Provider)
	}

	// Mock provider returns fail_tool on first generation, then yields on second
	toolCall := domain.ToolCall{
		ID:   "call_123",
		Type: "function",
		Function: struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}{
			Name:      "fail_tool",
			Arguments: json.RawMessage(`{}`),
		},
	}
	hop := 0
	mockProvider.StreamHandler = func(messages []domain.Message, availableTools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
		hop++
		if hop == 1 {
			return "", "", []domain.ToolCall{toolCall}, nil
		}
		return "Acknowledged failure.", "", nil, nil
	}

	eventCh := make(chan engine.HarnessEvent, 64)
	asstNode, err := lhp.Harness.ExecuteTurn(context.Background(), engine.TurnRequest{
		SessionID:  "main",
		UserNodeID: userNode.ID,
		Message:    "trigger fail_tool",
	}, eventCh)
	if err != nil {
		t.Fatal(err)
	}

	// Verify observations on the assistant node
	if len(asstNode.Observations) != 1 {
		t.Fatalf("expected 1 observation, got %d", len(asstNode.Observations))
	}

	obs := asstNode.Observations[0]
	if obs.ToolCallID != "call_123" {
		t.Errorf("expected ToolCallID 'call_123', got '%s'", obs.ToolCallID)
	}

	if !strings.Contains(obs.Result, "something went wrong") {
		t.Errorf("expected observation to contain error, got: %s", obs.Result)
	}
}

func TestConfigCommand_RunnerOptions(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	ollamaProvider := providers.NewOllamaProvider("http://localhost:11434/api/chat", "gemma", nil)
	m := NewModel(cfg, graph, storage, ollamaProvider, "")

	// 1. Set Temperature
	if _, err := applyConfigField(&m, "temp", "0.75"); err != nil {
		t.Fatalf("expected applyConfigField temp to succeed: %v", err)
	}
	if m.Config.Server == nil || m.Config.Server.Options == nil || m.Config.Server.Options.Temperature == nil || *m.Config.Server.Options.Temperature != 0.75 {
		t.Errorf("expected temperature to be 0.75, got %v", m.Config.Server)
	}
	if ollamaProvider.Options == nil || ollamaProvider.Options.Temperature == nil || *ollamaProvider.Options.Temperature != 0.75 {
		t.Errorf("expected provider options temperature to be 0.75, got %v", ollamaProvider.Options.Temperature)
	}

	// 2. Set Top-P
	_, _ = applyConfigField(&m, "top_p", "0.95")
	if m.Config.Server.Options.TopP == nil || *m.Config.Server.Options.TopP != 0.95 {
		t.Errorf("expected top_p to be 0.95, got %v", m.Config.Server.Options.TopP)
	}

	// 3. Set Top-K
	_, _ = applyConfigField(&m, "top_k", "50")
	if m.Config.Server.Options.TopK == nil || *m.Config.Server.Options.TopK != 50 {
		t.Errorf("expected top_k to be 50, got %v", m.Config.Server.Options.TopK)
	}

	// 4. Set Context Size
	_, _ = applyConfigField(&m, "ctx", "32768")
	if m.Config.Server.Options.NumCtx == nil || *m.Config.Server.Options.NumCtx != 32768 {
		t.Errorf("expected num_ctx to be 32768, got %v", m.Config.Server.Options.NumCtx)
	}

	// 5. Set Max Tokens
	_, _ = applyConfigField(&m, "max_tokens", "4096")
	if m.Config.Server.Options.MaxTokens == nil || *m.Config.Server.Options.MaxTokens != 4096 {
		t.Errorf("expected max_tokens to be 4096, got %v", m.Config.Server.Options.MaxTokens)
	}

	// 6. Reset Temperature
	_, _ = applyConfigField(&m, "temp", "default")
	if m.Config.Server.Options.Temperature != nil {
		t.Errorf("expected temperature to be reset to nil, got %v", m.Config.Server.Options.Temperature)
	}

	// 7. Test display output
	m.HandleCommand("/config")
	if m.ViewportOverride == "" {
		t.Fatal("expected /config with no args to set ViewportOverride")
	}

	// Verify that the saved config file was written to tmpDir and NOT user's real config directory
	savedData, err := os.ReadFile(filepath.Join(tmpDir, "config.json"))
	if err != nil {
		t.Fatalf("expected config.json to be saved in tmpDir: %v", err)
	}
	var loaded config.Config
	if err := json.Unmarshal(savedData, &loaded); err != nil {
		t.Fatalf("failed to unmarshal saved config: %v", err)
	}
	if loaded.Server == nil || loaded.Server.Options == nil || loaded.Server.Options.TopP == nil || *loaded.Server.Options.TopP != 0.95 {
		t.Errorf("expected saved top_p to be 0.95, got %v", loaded.Server)
	}
}

func TestViewportOverrideTextInputAndLiveUpdate(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "please-test-override")
	defer os.RemoveAll(tmpDir)
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{ResponseContent: "Response"}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial setup
	m.TextInput.SetValue("System prompt")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	// 2. Open /config view
	m.TextInput.SetValue("/config")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.ViewportOverride == "" {
		t.Fatal("expected /config to set ViewportOverride")
	}

	// 3. Keystrokes while config view is active must NOT leak to TextInput (ADR-017 isolation)
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	if m.TextInput.Value() != "" {
		t.Fatalf("keystrokes leaked into TextInput during config view! Got: %q", m.TextInput.Value())
	}

	// 4. Update settings via applyConfigField while config view is open; verify live-updating
	cfgLayer := m.ViewStack.Top().(*ConfigLayer)
	cfgLayer.setModel(&m)
	if _, err := applyConfigField(&m, "temp", "0.85"); err != nil {
		t.Fatalf("applyConfigField temp failed: %v", err)
	}
	cfgLayer.refreshOverride()
	if m.Config.Server.Options == nil || m.Config.Server.Options.Temperature == nil || *m.Config.Server.Options.Temperature != 0.85 {
		t.Fatalf("expected temperature to be 0.85, got %v", m.Config.Server.Options)
	}
	if !strings.Contains(m.ViewportOverride, "0.85") {
		t.Errorf("expected ViewportOverride to live-update with new temperature, got:\n%s", m.ViewportOverride)
	}

	_, _ = applyConfigField(&m, "penalty", "1.10")
	cfgLayer.refreshOverride()
	if m.Config.Server.Options.RepeatPenalty == nil || *m.Config.Server.Options.RepeatPenalty != 1.10 {
		t.Fatalf("expected repeat penalty to be 1.10, got %v", m.Config.Server.Options.RepeatPenalty)
	}
	if !strings.Contains(m.ViewportOverride, "1.10") {
		t.Errorf("expected ViewportOverride to live-update with new repeat penalty, got:\n%s", m.ViewportOverride)
	}

	_, _ = applyConfigField(&m, "min_p", "0.05")
	cfgLayer.refreshOverride()
	if m.Config.Server.Options.MinP == nil || *m.Config.Server.Options.MinP != 0.05 {
		t.Fatalf("expected min_p to be 0.05, got %v", m.Config.Server.Options.MinP)
	}
	if !strings.Contains(m.ViewportOverride, "0.05") {
		t.Errorf("expected ViewportOverride to live-update with new min_p, got:\n%s", m.ViewportOverride)
	}

	// 4d. Update last_n 128 while config view is open
	_, _ = applyConfigField(&m, "last_n", "128")
	cfgLayer.refreshOverride()
	if m.Config.Server.Options.RepeatLastN == nil || *m.Config.Server.Options.RepeatLastN != 128 {
		t.Fatalf("expected repeat_last_n to be 128, got %v", m.Config.Server.Options.RepeatLastN)
	}
	if !strings.Contains(m.ViewportOverride, "128") {
		t.Errorf("expected ViewportOverride to live-update with new repeat_last_n, got:\n%s", m.ViewportOverride)
	}

	// 4e. Update freq 0.15 while config view is open
	_, _ = applyConfigField(&m, "freq", "0.15")
	cfgLayer.refreshOverride()
	if m.Config.Server.Options.FrequencyPenalty == nil || *m.Config.Server.Options.FrequencyPenalty != 0.15 {
		t.Fatalf("expected frequency penalty to be 0.15, got %v", m.Config.Server.Options.FrequencyPenalty)
	}
	if !strings.Contains(m.ViewportOverride, "0.15") {
		t.Errorf("expected ViewportOverride to live-update with new frequency penalty, got:\n%s", m.ViewportOverride)
	}

	// 4f. Update sandbox strict while config view is open
	_, _ = applyConfigField(&m, "sandbox", "strict")
	cfgLayer.refreshOverride()
	if m.Config.Server.SandboxPolicy != "strict" {
		t.Fatalf("expected sandbox policy to be 'strict', got %q", m.Config.Server.SandboxPolicy)
	}
	if !strings.Contains(m.ViewportOverride, "strict") {
		t.Errorf("expected ViewportOverride to live-update with new sandbox policy, got:\n%s", m.ViewportOverride)
	}

	// 5. Return to chat via Esc and send a regular chat message
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewStack.Top().Name() != "chat" {
		t.Fatalf("expected ViewStack to return to chat after esc, got %q", m.ViewStack.Top().Name())
	}
	if m.ViewportOverride != "" {
		t.Errorf("expected ViewportOverride to be cleared after esc, got %q", m.ViewportOverride)
	}

	m.TextInput.SetValue("Let's resume chat")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if !m.IsThinking {
		t.Error("expected IsThinking to be true after user message")
	}

	// Finish stream
	m, _ = updateModel(m, llmStreamFinishedMsg{parentID: m.CurrentID})

	// 6. Open /help view and test ESC dismiss
	m.TextInput.SetValue("/help")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.ViewportOverride == "" {
		t.Fatal("expected /help to set ViewportOverride")
	}

	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewportOverride != "" {
		t.Errorf("expected ESC to clear ViewportOverride, got %q", m.ViewportOverride)
	}
}

func TestConfigCommand_Workspace(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial workspace display
	m.HandleCommand("/config")
	cfgLayer := m.ViewStack.Top().(*ConfigLayer)
	if !strings.Contains(m.ViewportOverride, "(current directory)") {
		t.Errorf("expected initial workspace to be (current directory), got:\n%s", m.ViewportOverride)
	}

	// 2. Set workspace to custom directory
	customWs := t.TempDir()
	_, _ = applyConfigField(&m, "workspace", customWs)
	cfgLayer.refreshOverride()
	if m.Config.Server.WorkspaceDir != customWs {
		t.Errorf("expected WorkspaceDir to be %s, got %s", customWs, m.Config.Server.WorkspaceDir)
	}

	// Check updated /config view
	if !strings.Contains(m.ViewportOverride, customWs) {
		t.Errorf("expected ViewportOverride to show %s, got:\n%s", customWs, m.ViewportOverride)
	}

	// 3. Reset workspace to default
	_, _ = applyConfigField(&m, "workspace", "default")
	cfgLayer.refreshOverride()
	if m.Config.Server.WorkspaceDir != "" {
		t.Errorf("expected WorkspaceDir to be empty after reset, got %s", m.Config.Server.WorkspaceDir)
	}
	if !strings.Contains(m.ViewportOverride, "(current directory)") {
		t.Errorf("expected ViewportOverride to show (current directory), got:\n%s", m.ViewportOverride)
	}
}

func TestConfigCommand_EncryptionKey(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial display shows disabled
	m.HandleCommand("/config")
	cfgLayer := m.ViewStack.Top().(*ConfigLayer)
	if !strings.Contains(m.ViewportOverride, "Encryption Key:") || !strings.Contains(m.ViewportOverride, "(disabled)") {
		t.Errorf("expected initial encryption to be (disabled), got:\n%s", m.ViewportOverride)
	}

	// 2. Set encryption key
	secretKey := "super-secret-key-12345"
	_, _ = applyConfigField(&m, "key", secretKey)
	cfgLayer.refreshOverride()
	if m.Config.Server.EncryptionKey != secretKey {
		t.Errorf("expected EncryptionKey to be %s, got %s", secretKey, m.Config.Server.EncryptionKey)
	}

	// 3. Verify /config displays redacted key and NEVER reveals plaintext
	if strings.Contains(m.ViewportOverride, secretKey) {
		t.Fatalf("security violation: plaintext encryption key leaked in /config sheet display")
	}
	if !strings.Contains(m.ViewportOverride, "•••••••• (configured)") {
		t.Errorf("expected redacted encryption display, got:\n%s", m.ViewportOverride)
	}

	// 4. Reset encryption key
	_, _ = applyConfigField(&m, "key", "default")
	cfgLayer.refreshOverride()
	if m.Config.Server.EncryptionKey != "" {
		t.Errorf("expected EncryptionKey to be empty after reset, got %s", m.Config.Server.EncryptionKey)
	}
	if strings.Contains(m.ViewportOverride, "•••••••• (configured)") {
		t.Errorf("expected disabled encryption display after reset, got:\n%s", m.ViewportOverride)
	}
}

func TestNavigateToNode_AssistantAndUserTurns(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Mock assistant reply",
	}
	pacing := false
	cfg := &config.Config{Client: &config.ClientConfig{NaturalPacing: &pacing}}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Build conversation: Root System -> User1 -> Assistant1 -> User2 -> Assistant2
	sysNode, _ := m.Manager.CreateNode("", domain.RoleSystem, "System prompt", false)
	m.CurrentID = sysNode.ID

	user1, _ := m.Manager.CreateNode(sysNode.ID, domain.RoleUser, "First question from user", false)
	asst1, _ := m.Manager.CreateNode(user1.ID, domain.RoleAssistant, "First answer from assistant", false)
	user2, _ := m.Manager.CreateNode(asst1.ID, domain.RoleUser, "Second question from user with detail", false)
	user2.Images = []string{"/tmp/test.png"}
	_ = m.Manager.Storage.SaveNode(user2)
	asst2, _ := m.Manager.CreateNode(user2.ID, domain.RoleAssistant, "Second answer from assistant", false)
	m.CurrentID = asst2.ID
	m.SetupMode = false
	m.updateViewportContent()

	// 2. Test navigating to an Assistant Turn via /jump
	m.HandleCommand("/jump " + asst1.ID)
	if m.CurrentID != asst1.ID {
		t.Fatalf("expected CurrentID to be asst1 %s, got %s", asst1.ID, m.CurrentID)
	}
	if m.TextInput.Value() != "" {
		t.Fatalf("expected TextInput to be empty when jumping to assistant turn, got %q", m.TextInput.Value())
	}
	if len(m.PendingImages) != 0 {
		t.Fatalf("expected PendingImages to be empty, got %v", m.PendingImages)
	}

	// 3. Test navigating to a User Turn via /jump (Rewind & Edit)
	m.HandleCommand("/jump " + user2.ID)
	if m.CurrentID != asst1.ID {
		t.Fatalf("expected CurrentID to rewind to user2's parent (asst1 %s), got %s", asst1.ID, m.CurrentID)
	}
	if m.TextInput.Value() != "Second question from user with detail" {
		t.Fatalf("expected TextInput to contain user2 content, got %q", m.TextInput.Value())
	}
	if len(m.PendingImages) != 1 || m.PendingImages[0] != "/tmp/test.png" {
		t.Fatalf("expected PendingImages to restore user2 images, got %v", m.PendingImages)
	}
	if !strings.Contains(m.Notification, "Rewound") {
		t.Errorf("expected notification about rewinding, got %q", m.Notification)
	}
	// Verify chat history rendered only up to asst1 (user2 should not be in active chat buffer)
	if strings.Contains(m.ChatHistoryBuffer, "Second question from user with detail") {
		t.Errorf("expected chat history buffer to exclude rewound user2 prompt, got:\n%s", m.ChatHistoryBuffer)
	}
	if !strings.Contains(m.ChatHistoryBuffer, "First answer from assistant") {
		t.Errorf("expected chat history buffer to include asst1, got:\n%s", m.ChatHistoryBuffer)
	}

	// 4. Test submitting modified turn creates a new branch off asst1
	m.TextInput.SetValue("Modified second question branching off asst1")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	// Process stream finish
	m, _ = updateModel(m, llmStreamFinishedMsg{parentID: m.CurrentID})

	// Assert the new leaf's lineage leads back to asst1
	newPath, err := m.Manager.GetPath(m.CurrentID)
	if err != nil || len(newPath) < 4 {
		t.Fatalf("unexpected new path: %v, err: %v", newPath, err)
	}
	// newPath should be: [sysNode, user1, asst1, newUserBranch, newAsstBranch]
	if newPath[2].ID != asst1.ID {
		t.Errorf("expected branch ancestor to be asst1 %s, got %s", asst1.ID, newPath[2].ID)
	}
	if newPath[3].Content != "Modified second question branching off asst1" {
		t.Errorf("expected new user branch content, got %s", newPath[3].Content)
	}

	// 5. Test Map Mode Enter key on a user turn
	m.HandleCommand("/map")
	if m.ViewMode != ModeMap {
		t.Fatalf("expected ViewMode to be ModeMap, got %v", m.ViewMode)
	}
	// Find index of user1 in MapNodeIDs
	user1Idx := -1
	for i, id := range m.MapNodeIDs {
		if id == user1.ID {
			user1Idx = i
			break
		}
	}
	if user1Idx == -1 {
		t.Fatalf("user1 %s not found in MapNodeIDs: %v", user1.ID, m.MapNodeIDs)
	}
	m.MapSelectionIndex = user1Idx
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.ViewMode != ModeChat {
		t.Errorf("expected ViewMode to return to ModeChat after enter, got %v", m.ViewMode)
	}
	if m.CurrentID != sysNode.ID {
		t.Errorf("expected CurrentID to rewind to user1's parent (sysNode %s), got %s", sysNode.ID, m.CurrentID)
	}
	if m.TextInput.Value() != "First question from user" {
		t.Errorf("expected TextInput to contain user1 content, got %q", m.TextInput.Value())
	}
}

func TestContextStats_DynamicColoring(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	pacing := false
	numCtx := 1000 // Small context limit for testing thresholds
	cfg := &config.Config{
		Client: &config.ClientConfig{NaturalPacing: &pacing},
		Server: &config.ServerConfig{
			Options: &domain.ModelOptions{NumCtx: &numCtx},
		},
	}
	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial empty state: < 60% -> Emerald green
	used, limit, pct, color := m.ContextStats()
	if limit != 1000 {
		t.Errorf("expected limit 1000, got %d", limit)
	}
	if pct >= 60 {
		t.Errorf("expected low initial pct, got %d", pct)
	}
	if color != lipgloss.Color("#4ade80") {
		t.Errorf("expected emerald green color, got %v", color)
	}

	// 2. Medium state: ~70% -> Amber gold
	m.TextInput.SetValue(strings.Repeat("a", 2600)) // ~684 tokens -> 68%
	used, _, pct, color = m.ContextStats()
	if pct < 60 || pct >= 85 {
		t.Errorf("expected amber pct (60-85), got %d (used: %d)", pct, used)
	}
	if color != lipgloss.Color("#facc15") {
		t.Errorf("expected amber color, got %v", color)
	}

	// 3. High state: > 85% -> Rose coral
	m.TextInput.SetValue(strings.Repeat("a", 3600)) // ~947 tokens -> 94%
	_, _, pct, color = m.ContextStats()
	if pct < 85 {
		t.Errorf("expected coral pct (>85), got %d", pct)
	}
	if color != lipgloss.Color("#fb7185") {
		t.Errorf("expected coral color, got %v", color)
	}
}

func TestRemoteDaemonEvents_LiveSync_EmptyCurrentID(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	// Create root node in storage
	rootNode, err := mgr.CreateNode("", domain.RoleSystem, "You are a helpful assistant.", false)
	if err != nil {
		t.Fatalf("failed to create root node: %v", err)
	}

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, "")
	m.RemoteURL = "http://127.0.0.1:8443"

	// Simulate receiving a node_saved event on initial sync
	eventMsg := remoteDaemonEventMsg{
		Event: server.DaemonEvent{
			Type: server.EventNodeSaved,
			Payload: map[string]interface{}{
				"node_id":   rootNode.ID,
				"parent_id": "",
				"role":      "system",
			},
		},
	}

	updatedModel, _ := m.handleRemoteDaemonEvent(eventMsg)
	updatedM := updatedModel.(*Model)

	if updatedM.CurrentID != rootNode.ID {
		t.Errorf("expected empty CurrentID to initialize to %s, got %s", rootNode.ID, updatedM.CurrentID)
	}
}

func TestRemoteDaemonEvents_CameraNotHijacked(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, err := mgr.CreateNode("", domain.RoleSystem, "You are a helpful assistant.", false)
	if err != nil {
		t.Fatalf("failed to create root node: %v", err)
	}

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, rootNode.ID)
	m.RemoteURL = "http://127.0.0.1:8443"

	// Simulate receiving a remote node_saved event from another connected terminal
	newNode, err := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Message from Terminal 2", false)
	if err != nil {
		t.Fatalf("failed to create new node: %v", err)
	}

	eventMsg := remoteDaemonEventMsg{
		Event: server.DaemonEvent{
			Type: server.EventNodeSaved,
			Payload: map[string]interface{}{
				"node_id":   newNode.ID,
				"parent_id": rootNode.ID,
				"role":      "user",
			},
		},
	}

	updatedModel, _ := m.handleRemoteDaemonEvent(eventMsg)
	updatedM := updatedModel.(*Model)

	// User's active cursor must NOT be yanked forward
	if updatedM.CurrentID != rootNode.ID {
		t.Errorf("expected CurrentID to remain on active node %s, but got hijacked to %s", rootNode.ID, updatedM.CurrentID)
	}

	// But the local graph should be synced with the new node
	if _, getErr := updatedM.Manager.GetNode(newNode.ID); getErr != nil {
		t.Errorf("expected graph to contain new remote node %s, but got error: %v", newNode.ID, getErr)
	}
}

func TestThoughtFolding_TabAndShiftTab(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	userNode, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "User prompt", false)
	asstNode, _ := mgr.CreateAssistantNode(userNode.ID, "Assistant response", "This is an internal reasoning thought process.", nil, false)

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, asstNode.ID)
	m.Width = 80

	// 1. Initial State: Folded by default (DefaultFoldThoughts = true)
	rendered := m.renderNode(asstNode)
	if !strings.Contains(rendered, "▶ Thought Process") {
		t.Errorf("expected folded badge '▶ Thought Process', got:\n%s", rendered)
	}
	if strings.Contains(rendered, "This is an internal reasoning thought process.") {
		t.Errorf("expected thought text to be hidden when folded, got:\n%s", rendered)
	}

	// 2. Press Tab: Expands the active node
	tabMsg := tea.KeyMsg{Type: tea.KeyTab}
	resM, _, handled := m.handleChatKeys(tabMsg)
	if !handled {
		t.Errorf("expected Tab to be handled in ModeChat")
	}
	m = *resM

	renderedExpanded := m.renderNode(asstNode)
	if !strings.Contains(renderedExpanded, "▼ Thought Process") {
		t.Errorf("expected expanded badge '▼ Thought Process', got:\n%s", renderedExpanded)
	}
	if !strings.Contains(renderedExpanded, "This is an internal reasoning thought process.") {
		t.Errorf("expected thought text to be visible when expanded, got:\n%s", renderedExpanded)
	}

	// 3. Press Tab again: Folds back
	resM, _, _ = m.handleChatKeys(tabMsg)
	m = *resM
	renderedFoldedAgain := m.renderNode(asstNode)
	if !strings.Contains(renderedFoldedAgain, "▶ Thought Process") {
		t.Errorf("expected folded badge after 2nd Tab, got:\n%s", renderedFoldedAgain)
	}

	// 4. Test /fold command
	foldCmd := &FoldCommand{}
	foldModel, _ := foldCmd.Execute(&m, nil)
	m = *foldModel.(*Model)
	if !m.isThoughtExpanded(asstNode.ID) {
		t.Errorf("expected /fold to expand thought")
	}

	// 5. Test /fold all
	foldAllModel, _ := foldCmd.Execute(&m, []string{"all"})
	m = *foldAllModel.(*Model)
	if m.isThoughtExpanded(asstNode.ID) {
		t.Errorf("expected /fold all to collapse when all were expanded")
	}
}

func TestMapMode_LiveSync_SelectionPreserved(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	user1, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Turn 1", false)
	_, _ = mgr.CreateNode(rootNode.ID, domain.RoleUser, "Turn 2", false)

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, rootNode.ID)
	m.ViewMode = ModeMap
	m.syncMapSelection()

	// Select user1 in the map
	var user1Index int = -1
	for i, id := range m.MapNodeIDs {
		if id == user1.ID {
			user1Index = i
			break
		}
	}
	if user1Index == -1 {
		t.Fatalf("expected user1 to be in MapNodeIDs")
	}
	m.MapSelectionIndex = user1Index

	// Simulate receiving EventNodeSaved from remote daemon for a new turn under root
	newNode, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Turn 3 (New)", false)
	eventMsg := remoteDaemonEventMsg{
		Event: server.DaemonEvent{
			Type: server.EventNodeSaved,
			Payload: map[string]interface{}{
				"node_id":   newNode.ID,
				"parent_id": rootNode.ID,
				"role":      "user",
			},
		},
	}

	updatedModel, _ := m.handleRemoteDaemonEvent(eventMsg)
	updatedM := updatedModel.(*Model)

	// Verify that the currently highlighted node remains user1.ID
	selectedNodeID := updatedM.MapNodeIDs[updatedM.MapSelectionIndex]
	if selectedNodeID != user1.ID {
		t.Errorf("expected selected node to remain user1 (%s), but got %s (index: %d)", user1.ID, selectedNodeID, updatedM.MapSelectionIndex)
	}
}

func TestMapMode_LiveSync_PrunedSelectionFallback(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	userNode, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "To be pruned", false)

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, userNode.ID)
	m.ViewMode = ModeMap
	m.syncMapSelection()

	// Highlight userNode
	for i, id := range m.MapNodeIDs {
		if id == userNode.ID {
			m.MapSelectionIndex = i
			break
		}
	}

	// Prune userNode
	_ = mgr.PruneBranch(userNode.ID)

	eventMsg := remoteDaemonEventMsg{
		Event: server.DaemonEvent{
			Type: server.EventBranchPruned,
			Payload: map[string]interface{}{
				"root_id": userNode.ID,
			},
		},
	}

	updatedModel, _ := m.handleRemoteDaemonEvent(eventMsg)
	updatedM := updatedModel.(*Model)

	// Verify MapSelectionIndex clamped safely to rootNode
	if len(updatedM.MapNodeIDs) == 0 {
		t.Fatalf("expected at least rootNode to remain in MapNodeIDs")
	}
	selectedNodeID := updatedM.MapNodeIDs[updatedM.MapSelectionIndex]
	if selectedNodeID != rootNode.ID {
		t.Errorf("expected selection to fall back to rootNode (%s), got %s", rootNode.ID, selectedNodeID)
	}
}

func TestSignat_MapAndChatRendering(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "You are a code assistant 🤖💻", false)
	userNode, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Write a sorting function", false)
	asstNode, _ := mgr.CreateAssistantNode(userNode.ID, "Here is the quicksort implementation:\n```go\nfunc sort() {}\n```\n\n🛠️⚡", "", nil, false)

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, nil, asstNode.ID)
	m.Width = 80

	// 1. Verify signat extracted into metadata
	if asstNode.Metadata["signat"] != "🛠️⚡" {
		t.Errorf("expected assistant signat to be '🛠️⚡', got %q", asstNode.Metadata["signat"])
	}
	if rootNode.Metadata["signat"] != "🤖💻" {
		t.Errorf("expected root signat to be '🤖💻', got %q", rootNode.Metadata["signat"])
	}

	// 2. Verify Map View renders signats
	mapStr := m.generateMapString()
	if !strings.Contains(mapStr, "🛠️⚡") {
		t.Errorf("expected map string to contain assistant signat '🛠️⚡', got:\n%s", mapStr)
	}
	if !strings.Contains(mapStr, "🤖💻") {
		t.Errorf("expected map string to contain root signat '🤖💻', got:\n%s", mapStr)
	}

	// 3. Verify Chat View renders signats in role header
	renderedNode := m.renderNode(asstNode)
	if !strings.Contains(renderedNode, "assistant 🛠️⚡:") {
		t.Errorf("expected chat rendering to contain 'assistant 🛠️⚡:', got:\n%s", renderedNode)
	}
}

func TestCompactCommand_AndNavigation(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "You are George 🦉📚", false)
	userNode, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Write tests", false)
	asstNode, _ := mgr.CreateAssistantNode(userNode.ID, "Tests written 🛠️💻", "", nil, false)

	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Milestone: All tests written successfully.",
	}

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, mockProvider, asstNode.ID)
	m.Width = 80

	// 1. Execute /compact command
	newModel, cmd, handled := m.HandleCommand("/compact focus on testing")
	if !handled {
		t.Fatalf("expected /compact command to be handled")
	}
	mModel := newModel.(*Model)
	if cmd == nil {
		t.Fatalf("expected /compact to return a batch command")
	}

	// 2. Execute the returned compaction command Msg
	msg := cmd()
	newModel2, _ := mModel.Update(msg)
	m2 := newModel2.(*Model)

	// 3. Verify CurrentID transitioned to the new Supernode
	if m2.CurrentID == asstNode.ID {
		t.Errorf("expected CurrentID to move away from old leaf %s to supernode", asstNode.ID)
	}

	superNode, err := mgr.GetNode(m2.CurrentID)
	if err != nil {
		t.Fatalf("failed to find supernode %s: %v", m2.CurrentID, err)
	}

	if superNode.Role != domain.RoleSummary {
		t.Errorf("expected new CurrentID node to have RoleSummary, got %s", superNode.Role)
	}

	if !strings.Contains(superNode.Content, "🎯 Trajectory: 🛠️💻") {
		t.Errorf("expected supernode to contain trajectory header, got: %s", superNode.Content)
	}
}

func TestAttachCommand_SpacesAndQuotes(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "Chat Agents")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("failed to create test dir with space: %v", err)
	}
	imgPath := filepath.Join(subDir, "my portrait.png")
	if err := os.WriteFile(imgPath, []byte("fake image data"), 0644); err != nil {
		t.Fatalf("failed to write test image: %v", err)
	}

	graph := graph.NewGraph()
	storage := storage.NewJSONLStorage(filepath.Join(tmpDir, "vault.jsonl"), "")
	m := NewModel(&config.Config{}, graph, storage, &providers.MockLLMProvider{}, "")

	// 1. Unquoted path with spaces
	m.HandleCommand("/attach " + imgPath)
	if len(m.PendingImages) != 1 || m.PendingImages[0] != imgPath {
		t.Errorf("expected unquoted path with spaces to attach successfully, got %v (notification: %q)", m.PendingImages, m.Notification)
	}

	// Reset
	m.PendingImages = nil

	// 2. Quoted path with spaces
	m.HandleCommand(fmt.Sprintf("/image %q", imgPath))
	if len(m.PendingImages) != 1 || m.PendingImages[0] != imgPath {
		t.Errorf("expected quoted path with spaces to attach successfully, got %v (notification: %q)", m.PendingImages, m.Notification)
	}
}

func TestConfigCommand_Telemetry(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	graph := graph.NewGraph()
	storage := storage.NewJSONLStorage(filepath.Join(tmpDir, "vault.jsonl"), "")
	m := NewModel(&config.Config{}, graph, storage, &providers.MockLLMProvider{}, "")

	// 1. Check default: disabled
	if m.Config.EnableAmbientTelemetry() {
		t.Fatal("expected ambient telemetry to default to disabled")
	}

	// 2. Toggle ON
	_, _ = applyConfigField(&m, "telemetry", "on")
	if !m.Config.EnableAmbientTelemetry() {
		t.Errorf("expected ambient telemetry to be enabled, got false")
	}
	if m.Manager != nil && !m.Manager.AmbientTelemetry {
		t.Errorf("expected manager.AmbientTelemetry to be true, got false")
	}

	// 3. Verify in /config render output
	m.HandleCommand("/config")
	if !strings.Contains(m.ViewportOverride, "Ambient Telemetry:") || !strings.Contains(m.ViewportOverride, "enabled (bounded XML leaf envelope)") {
		t.Errorf("expected /config to display enabled telemetry, got:\n%s", m.ViewportOverride)
	}

	// 4. Toggle OFF
	_, _ = applyConfigField(&m, "telemetry", "off")
	if m.Config.EnableAmbientTelemetry() {
		t.Errorf("expected ambient telemetry to be disabled, got true")
	}
	if m.Manager != nil && m.Manager.AmbientTelemetry {
		t.Errorf("expected manager.AmbientTelemetry to be false, got true")
	}

	// 5. Verify updated /config render output
	m.HandleCommand("/config")
	if !strings.Contains(m.ViewportOverride, "disabled (pure human turns)") {
		t.Errorf("expected /config to display disabled telemetry, got:\n%s", m.ViewportOverride)
	}
}

func TestSessionCommand(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to init storage: %v", err)
	}
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, "System root", false)
	user1, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Main user message", false)
	mainAsst, _ := mgr.CreateAssistantNode(user1.ID, "Main response", "", nil, false)
	_ = storage.SaveSessionHead("main", mainAsst.ID)

	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, graph, storage, &providers.MockLLMProvider{}, mainAsst.ID)
	m.SessionID = "main"

	// 1. Test /session status
	m.HandleCommand("/session")
	if !strings.Contains(m.Notification, `Active session: "main"`) {
		t.Errorf("expected notification to mention active session 'main', got: %q", m.Notification)
	}

	// 2. Test /session list
	m.HandleCommand("/session list")
	if !strings.Contains(m.ViewportOverride, "--- Active Sessions ---") || !strings.Contains(m.ViewportOverride, "main") {
		t.Errorf("expected /session list to show main session, got:\n%s", m.ViewportOverride)
	}

	// 3. Test /session switch experiment
	user2, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Experiment user message", false)
	expAsst, _ := mgr.CreateAssistantNode(user2.ID, "Experiment response", "", nil, false)
	_ = storage.SaveSessionHead("experiment", expAsst.ID)

	m.HandleCommand("/session switch experiment")
	if m.SessionID != "experiment" {
		t.Errorf("expected SessionID to be 'experiment', got %q", m.SessionID)
	}
	if m.CurrentID != expAsst.ID {
		t.Errorf("expected CurrentID to jump to experiment head %s, got %s", expAsst.ID, m.CurrentID)
	}

	// 4. Test /session shortcut to switch back to main
	m.HandleCommand("/session main")
	if m.SessionID != "main" {
		t.Errorf("expected SessionID to be 'main', got %q", m.SessionID)
	}
	if m.CurrentID != mainAsst.ID {
		t.Errorf("expected CurrentID to jump back to main head %s, got %s", mainAsst.ID, m.CurrentID)
	}
}

func TestLocalHarnessProvider_TUIIntegration(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mgr := engine.NewManager(graph, storage)

	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			return "Hello from LocalHarnessProvider! 🦉☕", "Thinking...", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	pacing := false
	cfg.Client.NaturalPacing = &pacing
	harness := engine.NewSessionHarness(mgr, mockProvider, cfg)
	localProvider := engine.NewLocalHarnessProvider(harness, "main")

	m := NewModel(cfg, graph, storage, localProvider, "")
	m.SessionID = "main"

	// Simulate user typing a message
	userNode, _ := mgr.CreateNode("", domain.RoleUser, "Hi", false)
	m.CurrentID = userNode.ID

	// Trigger stream via LocalHarnessProvider
	contentChan, _, _, _ := localProvider.GenerateResponseStream(
		context.Background(),
		[]domain.Message{{Role: domain.RoleUser, Content: "Hi", ID: userNode.ID}},
		nil,
	)

	// Stream chunks into TUI
	for chunk := range contentChan {
		newM, _ := m.handleLLMStream(llmStreamMsg{content: chunk, activeNodeID: userNode.ID})
		m = *newM.(*Model)
	}

	// Stream finished
	newM, _ := m.handleLLMStreamFinished(llmStreamFinishedMsg{activeNodeID: userNode.ID})
	m = *newM.(*Model)

	// Verify that m.CurrentID advanced to the assistant node created by the harness
	if m.CurrentID == userNode.ID {
		t.Errorf("expected m.CurrentID to advance to new assistant node, still at user node: %s", m.CurrentID)
	}

	asstNode, err := mgr.GetNode(m.CurrentID)
	if err != nil || asstNode == nil {
		t.Fatalf("failed to retrieve current node: %v", err)
	}
	if asstNode.Role != domain.RoleAssistant {
		t.Errorf("expected RoleAssistant, got: %s", asstNode.Role)
	}
	if !strings.Contains(asstNode.Content, "Hello from LocalHarnessProvider") {
		t.Errorf("expected assistant content, got: %q", asstNode.Content)
	}
}

func TestConfigCommand_Worktree(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initially disabled
	if m.Config.EnableWorktreeIsolation() {
		t.Errorf("expected worktree isolation initially disabled")
	}

	// 2. Enable via applyConfigField worktree on
	_, _ = applyConfigField(&m, "worktree", "on")
	if !m.Config.EnableWorktreeIsolation() {
		t.Errorf("expected worktree isolation enabled after worktree on")
	}

	// 3. Disable via applyConfigField worktree off
	_, _ = applyConfigField(&m, "worktree", "off")
	if m.Config.EnableWorktreeIsolation() {
		t.Errorf("expected worktree isolation disabled after worktree off")
	}
}

func TestWorktreeCommand(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, storage, mockProvider, "")
	m.SessionID = "experiment"

	// 1. Status overview
	m.HandleCommand("/worktree")
	if !strings.Contains(m.ViewportOverride, "Git Worktree Sandboxing") {
		t.Errorf("expected ViewportOverride to contain 'Git Worktree Sandboxing', got: %s", m.ViewportOverride)
	}

	// 2. Usage on invalid subcommand
	m.HandleCommand("/worktree unknown_cmd")
	if !strings.Contains(m.Notification, "Usage:") {
		t.Errorf("expected Usage notification, got: %s", m.Notification)
	}
}

func TestConfigCommand_ReadOnlyMode(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()
	cfg.ReadOnly = true // External config passed via -c

	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Modifying config in read-only mode should update in-memory and warn user
	notice, err := applyConfigField(&m, "model", "test-model")
	if err != nil {
		t.Fatalf("unexpected error in read-only mode: %v", err)
	}
	m.Notification = notice
	if cfg.Server.Model != "test-model" {
		t.Errorf("expected in-memory model to update to 'test-model', got: %s", cfg.Server.Model)
	}
	if !strings.Contains(m.Notification, "in-memory only") {
		t.Errorf("expected in-memory notification, got: %s", m.Notification)
	}

	// 2. /pacing should update in-memory without error
	m.HandleCommand("/pacing off")
	if cfg.EnableNaturalPacing() {
		t.Errorf("expected natural pacing to be disabled in-memory")
	}
}

func TestSandboxCommand_AndFooterBadge(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial status display
	m.HandleCommand("/sandbox")
	if !strings.Contains(m.ViewportOverride, "Please Sandbox Security Perimeter") {
		t.Errorf("expected sandbox status view, got:\n%s", m.ViewportOverride)
	}
	if !strings.Contains(m.ViewportOverride, "STANDARD") {
		t.Errorf("expected standard default policy in view")
	}

	// 2. Initial footer badge should be [🛡️ STANDARD]
	footer := m.renderFooterHelp("help")
	if !strings.Contains(footer, "[🛡️ STANDARD]") {
		t.Errorf("expected standard badge in footer, got:\n%s", footer)
	}

	// 3. Switch to strict mode
	m.HandleCommand("/sandbox strict")
	if m.Config.Server.SandboxPolicy != "strict" {
		t.Fatalf("expected sandbox policy 'strict', got %q", m.Config.Server.SandboxPolicy)
	}
	if !strings.Contains(m.Notification, "STRICT") {
		t.Errorf("expected notification to mention STRICT, got %q", m.Notification)
	}
	footerStrict := m.renderFooterHelp("help")
	if !strings.Contains(footerStrict, "[🔒 STRICT]") {
		t.Errorf("expected [🔒 STRICT] badge in footer, got:\n%s", footerStrict)
	}

	// 4. Switch to permissive mode
	m.HandleCommand("/sandbox permissive")
	if m.Config.Server.SandboxPolicy != "permissive" {
		t.Fatalf("expected sandbox policy 'permissive', got %q", m.Config.Server.SandboxPolicy)
	}
	footerPermissive := m.renderFooterHelp("help")
	if !strings.Contains(footerPermissive, "[⚠️ PERMISSIVE]") {
		t.Errorf("expected [⚠️ PERMISSIVE] badge in footer, got:\n%s", footerPermissive)
	}

	// 5. Invalid policy
	m.HandleCommand("/sandbox yolo")
	if !strings.Contains(m.Notification, "Unknown sandbox policy") {
		t.Errorf("expected unknown policy warning, got: %s", m.Notification)
	}
}

func TestBellCommand_AndPhonicStaging(t *testing.T) {
	// Re-route BellWriter to a buffer so:
	// 1) Tests can assert on \a emission
	// 2) Tests are 100% silent and never ring terminal bells during go test
	var bellBuf bytes.Buffer
	oldBellWriter := BellWriter
	BellWriter = &bellBuf
	defer func() {
		BellWriter = oldBellWriter
	}()

	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	storage, _ := storage.NewSQLiteStorage(dbPath, "")
	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, storage, mockProvider, "")

	// 1. Initial default state: enabled
	if !m.Config.EnableBellOnTurnComplete() {
		t.Fatalf("expected bell to be enabled by default")
	}

	// 2. /bell toggles to disabled
	m.HandleCommand("/bell")
	if m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected bell to be disabled after toggle")
	}
	if !strings.Contains(m.Notification, "disabled") {
		t.Errorf("expected notification to say disabled, got: %s", m.Notification)
	}

	// 3. /bell toggles back to enabled
	m.HandleCommand("/bell")
	if !m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected bell to be enabled after second toggle")
	}
	if !strings.Contains(m.Notification, "enabled") {
		t.Errorf("expected notification to say enabled, got: %s", m.Notification)
	}

	// 4. Explicit /bell off and /bell on
	m.HandleCommand("/bell off")
	if m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected /bell off to disable bell")
	}
	m.HandleCommand("/bell on")
	if !m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected /bell on to enable bell")
	}

	// 5. applyConfigField bell on/off
	_, _ = applyConfigField(&m, "bell", "off")
	if m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected bell off to disable bell")
	}
	_, _ = applyConfigField(&m, "bell", "on")
	if !m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected bell on to enable bell")
	}

	// 6. Direct BellCmd execution writes \a to BellWriter
	bellBuf.Reset()
	cmd := BellCmd()
	_ = cmd()
	if bellBuf.String() != "\a" {
		t.Errorf("expected BellCmd to write \\a, got %q", bellBuf.String())
	}

	var execCmd func(tea.Cmd)
	execCmd = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				execCmd(sub)
			}
		}
	}

	// 7. Phonic staging: handleLLMStreamFinished emits BellCmd when enabled
	bellBuf.Reset()
	tr := true
	m.Config.Client.BellOnTurnComplete = &tr
	_, streamCmd := m.handleLLMStreamFinished(llmStreamFinishedMsg{})
	execCmd(streamCmd)
	if bellBuf.String() != "\a" {
		t.Errorf("expected stream finish to emit bell when enabled, got %q", bellBuf.String())
	}

	// 8. Phonic staging: handleLLMStreamFinished stays silent when disabled
	bellBuf.Reset()
	f := false
	m.Config.Client.BellOnTurnComplete = &f
	_, streamCmdDisabled := m.handleLLMStreamFinished(llmStreamFinishedMsg{})
	execCmd(streamCmdDisabled)
	if bellBuf.Len() != 0 {
		t.Errorf("expected stream finish to stay silent when disabled, got %q", bellBuf.String())
	}
}

func TestMemoriesCommand(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create sqlite storage: %v", err)
	}

	_ = store.SaveMemory(&storage.Memory{
		Key:      "tui_key",
		Content:  "TUI memory testing invariant",
		Category: storage.CategoryArchitecture,
		Scope:    storage.ScopeWorkspace,
	})

	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, store, mockProvider, "")
	m.SetupMode = false

	// 1. /memories listing transitions into ModeMemories deck
	m.HandleCommand("/memories")
	if m.ViewMode != ModeMemories {
		t.Errorf("expected ViewMode to be ModeMemories, got %v", m.ViewMode)
	}
	if len(m.MemoryDeck) != 1 || m.MemoryDeck[0].Key != "tui_key" {
		t.Errorf("expected MemoryDeck to have 1 card 'tui_key', got %v", m.MemoryDeck)
	}
	deckView := m.renderMemoriesView()
	if !strings.Contains(deckView, "Memory Deck") || !strings.Contains(deckView, "tui_key") {
		t.Errorf("expected /memories to render deck with seeded memory, got:\n%s", deckView)
	}

	// 2. /memories stats / diag
	m.HandleCommand("/memories stats")
	if !strings.Contains(m.ViewportOverride, "Memory Vault Telemetry & Health") || !strings.Contains(m.ViewportOverride, "Total Memories:    1") {
		t.Errorf("expected /memories stats output, got:\n%s", m.ViewportOverride)
	}

	// 3. /memories inspect <key> opens card directly in ModeMemories
	m.HandleCommand("/memories inspect tui_key")
	if m.ViewMode != ModeMemories || m.MemoryDetailCard == nil {
		t.Fatalf("expected /memories inspect to open card view, got mode=%v card=%v", m.ViewMode, m.MemoryDetailCard)
	}
	if m.MemoryDetailCard.Key != "tui_key" {
		t.Errorf("expected inspect card key 'tui_key', got %s", m.MemoryDetailCard.Key)
	}
	cardView := m.renderMemoriesView()
	if !strings.Contains(cardView, "Card: tui_key") || !strings.Contains(cardView, "TUI memory testing invariant") {
		t.Errorf("expected /memories inspect output, got:\n%s", cardView)
	}
	fullInspectView := m.View()
	if count := strings.Count(fullInspectView, "Card: tui_key"); count != 1 {
		t.Fatalf("expected /memories inspect to render card exactly once in m.View(), got %d occurrences:\n%s", count, fullInspectView)
	}

	// 4. /memory search
	m.HandleCommand("/memory search testing")
	if len(m.MemoryDeck) != 1 || m.MemoryDeck[0].Key != "tui_key" {
		t.Errorf("expected search to match tui_key in deck, got: %v", m.MemoryDeck)
	}

	// 5. /memory search nonexistent
	m.HandleCommand("/memory search nonexistent_random_term")
	if len(m.MemoryDeck) != 0 {
		t.Errorf("expected empty search deck, got: %v", m.MemoryDeck)
	}
	emptyView := m.renderMemoriesView()
	if !strings.Contains(emptyView, "No memories matching filter") {
		t.Errorf("expected empty search result message, got:\n%s", emptyView)
	}
}

func TestMemoriesDeckNavigation_AndPrune(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")
	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create sqlite storage: %v", err)
	}

	for _, key := range []string{"key_alpha", "key_beta", "key_gamma"} {
		_ = store.SaveMemory(&storage.Memory{
			Key:      key,
			Content:  "Content for " + key,
			Category: storage.CategoryWorkflow,
			Scope:    storage.ScopeWorkspace,
		})
	}

	graph := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := config.NewDefaultConfig()

	m := NewModel(cfg, graph, store, mockProvider, "")

	// Open memories deck
	m.HandleCommand("/memories")
	if m.ViewMode != ModeMemories || len(m.MemoryDeck) != 3 {
		t.Fatalf("expected ModeMemories with 3 cards, got mode=%v len=%d", m.ViewMode, len(m.MemoryDeck))
	}
	if m.MemoryDeckIndex != 0 {
		t.Fatalf("expected initial index 0, got %d", m.MemoryDeckIndex)
	}

	targetKey := m.MemoryDeck[2].Key

	// Step down via 'j'
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.MemoryDeckIndex != 1 {
		t.Errorf("expected index 1 after 'j', got %d", m.MemoryDeckIndex)
	}

	// Step down via down arrow
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.MemoryDeckIndex != 2 {
		t.Errorf("expected index 2 after down arrow, got %d", m.MemoryDeckIndex)
	}

	// Wrap around to top
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.MemoryDeckIndex != 0 {
		t.Errorf("expected index wrap to 0, got %d", m.MemoryDeckIndex)
	}

	// Wrap back to bottom via 'k'
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if m.MemoryDeckIndex != 2 {
		t.Errorf("expected index wrap to 2 via 'k', got %d", m.MemoryDeckIndex)
	}

	// Flip card via Enter
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.MemoryDetailCard == nil || m.MemoryDetailCard.Key != targetKey {
		t.Fatalf("expected card %q to open, got %v", targetKey, m.MemoryDetailCard)
	}

	// Exit card detail view back to deck via Esc
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.MemoryDetailCard != nil {
		t.Errorf("expected MemoryDetailCard to be nil after esc, got %v", m.MemoryDetailCard)
	}
	if m.ViewMode != ModeMemories {
		t.Errorf("expected still in ModeMemories after esc from card, got %v", m.ViewMode)
	}

	// Prune card at index 2 via 'x'
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if len(m.MemoryDeck) != 2 {
		t.Errorf("expected 2 cards left after prune, got %d", len(m.MemoryDeck))
	}
	mem, _ := store.GetMemory(storage.ScopeWorkspace, "", targetKey)
	if mem != nil {
		t.Errorf("expected %s to be deleted from store", targetKey)
	}

	// Exit deck back to chat via Esc
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewMode != ModeChat {
		t.Errorf("expected return to ModeChat after second esc, got %v", m.ViewMode)
	}
}

func TestTUI_ConfigOriginBadgesAndScopedSaving(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", "")
	t.Setenv("PLEASE_GLOBAL_DIR", globalDir)

	wsDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		wsDir = t.TempDir()
	}
	wsPlease := filepath.Join(wsDir, ".please")
	_ = os.MkdirAll(wsPlease, 0755)

	dbPath := filepath.Join(wsPlease, "vault.db")
	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create sqlite store: %v", err)
	}

	g := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}

	cfg := &config.Config{
		Version:       config.CurrentConfigVersion,
		WorkspaceRoot: wsDir,
		Server: &config.ServerConfig{
			Provider:  "ollama",
			Model:     "test-model",
			Endpoint:  "http://localhost:11434/api/chat",
			VaultPath: dbPath,
		},
		Client: &config.ClientConfig{},
		Origins: map[string]string{
			"server.model":      "workspace",
			"server.endpoint":   "global",
			"server.vault_path": "workspace anchor",
		},
	}

	m := NewModel(cfg, g, store, mockProvider, "")

	// 1. Verify ConfigLayer summary output includes provenance badges and scope
	cfgStr := NewConfigLayer(&m).RenderSummary()
	if !strings.Contains(cfgStr, "Active Scope:    Workspace") {
		t.Errorf("expected Active Scope: Workspace in ConfigLayer summary, got:\n%s", cfgStr)
	}
	if !strings.Contains(cfgStr, "[workspace override]") {
		t.Errorf("expected [workspace override] in ConfigLayer summary, got:\n%s", cfgStr)
	}
	if !strings.Contains(cfgStr, "[workspace anchor]") {
		t.Errorf("expected [workspace anchor] in ConfigLayer summary, got:\n%s", cfgStr)
	}
	if !strings.Contains(cfgStr, "[global preference]") {
		t.Errorf("expected [global preference] in ConfigLayer summary, got:\n%s", cfgStr)
	}

	// 2. Execute applyConfigField model new-project-model (Project setting)
	m.Notification, _ = applyConfigField(&m, "model", "new-project-model")
	if !strings.Contains(m.Notification, filepath.Join(wsPlease, "config.json")) {
		t.Errorf("expected notification to contain workspace config path, got: %s", m.Notification)
	}
	if m.Config.GetOrigin("server.model") != "workspace" {
		t.Errorf("expected origin workspace for model, got: %s", m.Config.GetOrigin("server.model"))
	}
	wsBytes, err := os.ReadFile(filepath.Join(wsPlease, "config.json"))
	if err != nil || !strings.Contains(string(wsBytes), "new-project-model") {
		t.Errorf("workspace config was not updated with new model: %v", err)
	}

	// 3. Execute /pacing off (Client setting)
	m.HandleCommand("/pacing off")
	if !strings.Contains(m.Notification, filepath.Join(globalDir, "config.json")) {
		t.Errorf("expected notification to contain global config path, got: %s", m.Notification)
	}
	if m.Config.GetOrigin("client.natural_pacing") != "global" {
		t.Errorf("expected origin global for natural_pacing, got: %s", m.Config.GetOrigin("client.natural_pacing"))
	}
	globalBytes, err := os.ReadFile(filepath.Join(globalDir, "config.json"))
	if err != nil || !strings.Contains(string(globalBytes), `"natural_pacing": false`) {
		t.Errorf("global config was not updated with natural_pacing: %v", err)
	}

	// 4. Execute /sandbox strict (Project setting)
	m.HandleCommand("/sandbox strict")
	if !strings.Contains(m.Notification, filepath.Join(wsPlease, "config.json")) {
		t.Errorf("expected notification to contain workspace config path, got: %s", m.Notification)
	}
	if m.Config.GetOrigin("server.sandbox_policy") != "workspace" {
		t.Errorf("expected origin workspace for sandbox_policy, got: %s", m.Config.GetOrigin("server.sandbox_policy"))
	}

	// 5. Execute applyConfigField key operator-secret (Operator secret: must persist to globalDir, never workspace)
	m.Notification, _ = applyConfigField(&m, "key", "operator-secret")
	if !strings.Contains(m.Notification, filepath.Join(globalDir, "config.json")) {
		t.Errorf("expected notification to contain global config path for key, got: %s", m.Notification)
	}
	if m.Config.GetOrigin("server.encryption_key") != "global" {
		t.Errorf("expected origin global for encryption_key, got: %s", m.Config.GetOrigin("server.encryption_key"))
	}
	globalBytesKey, err := os.ReadFile(filepath.Join(globalDir, "config.json"))
	if err != nil || !strings.Contains(string(globalBytesKey), "operator-secret") {
		t.Errorf("global config was not updated with encryption key: %v", err)
	}
	wsBytesKey, _ := os.ReadFile(filepath.Join(wsPlease, "config.json"))
	if strings.Contains(string(wsBytesKey), "operator-secret") {
		t.Errorf("leaked encryption key into workspace config file!")
	}

	// 6. Execute applyConfigField key "" (quoted empty string: must clear key, not set literal quotes)
	m.Notification, _ = applyConfigField(&m, "key", `""`)
	if m.Config.Server.EncryptionKey != "" {
		t.Errorf("expected empty encryption key after key \"\", got: %q", m.Config.Server.EncryptionKey)
	}
	globalBytesCleared, err := os.ReadFile(filepath.Join(globalDir, "config.json"))
	if err != nil || strings.Contains(string(globalBytesCleared), "operator-secret") {
		t.Errorf("global config still contains cleared key: %s", string(globalBytesCleared))
	}
}

func TestMemoryCardWrapping(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create sqlite store: %v", err)
	}

	longContent := "This is an extremely long single line memory entry designed to verify that the extended memory card view wraps properly within the viewport width rather than blowing past the container boundaries."
	_ = store.SaveMemory(&storage.Memory{
		Key:      "wrapping_test",
		Content:  longContent,
		Category: storage.CategoryArchitecture,
		Scope:    storage.ScopeWorkspace,
	})

	g := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{}
	cfg := &config.Config{}
	m := NewModel(cfg, g, store, mockProvider, "")
	m.Width = 80
	m.Viewport.Width = 76

	m.HandleCommand("/memories inspect wrapping_test")
	cardView := m.renderMemoriesView()

	if !strings.Contains(cardView, "Card: wrapping_test") {
		t.Fatalf("expected card title in view, got:\n%s", cardView)
	}

	dividerCount := 0
	for _, line := range strings.Split(cardView, "\n") {
		lineWidth := lipgloss.Width(line)
		if lineWidth > m.Viewport.Width {
			t.Errorf("line exceeded viewport width (%d > %d): %q", lineWidth, m.Viewport.Width, line)
		}
		// Outer border lines (top/bottom) must match viewport width exactly for symmetry
		if strings.HasPrefix(line, "╭") || strings.HasPrefix(line, "╰") {
			if lineWidth != m.Viewport.Width {
				t.Errorf("outer border line width %d does not match viewport width %d: %q", lineWidth, m.Viewport.Width, line)
			}
		}
		// Count inner divider lines inside the box (excluding top/bottom border corners)
		if strings.Contains(line, "│  ───") {
			dividerCount++
		}
	}

	// There should be exactly two inner divider lines (above and below content)
	if dividerCount != 2 {
		t.Errorf("expected exactly 2 inner divider lines, got %d:\n%s", dividerCount, cardView)
	}
}

func TestCompactionFinished_NotificationWithMemories(t *testing.T) {
	tmpDir := t.TempDir()
	store, _ := storage.NewSQLiteStorage(filepath.Join(tmpDir, "vault.db"), "")
	g := graph.NewGraph()
	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, g, store, &providers.MockLLMProvider{}, "")

	// Case 1: Multiple memories harvested
	node2 := &graph.Node{
		ID:       "super-1",
		Role:     domain.RoleSummary,
		Metadata: map[string]string{"memories_harvested": "2"},
	}
	resModel, _ := m.handleCompactionFinished(compactionFinishedMsg{node: node2})
	res := resModel.(*Model)
	expected2 := "Branch compacted into Supernode (🧠 harvested 2 workspace memories)."
	if res.Notification != expected2 {
		t.Errorf("expected notification %q, got %q", expected2, res.Notification)
	}

	// Case 2: Exactly 1 memory harvested (singular)
	node1 := &graph.Node{
		ID:       "super-2",
		Role:     domain.RoleSummary,
		Metadata: map[string]string{"memories_harvested": "1"},
	}
	resModel, _ = m.handleCompactionFinished(compactionFinishedMsg{node: node1})
	res = resModel.(*Model)
	expected1 := "Branch compacted into Supernode (🧠 harvested 1 workspace memory)."
	if res.Notification != expected1 {
		t.Errorf("expected notification %q, got %q", expected1, res.Notification)
	}

	// Case 3: Zero memories harvested
	node0 := &graph.Node{
		ID:       "super-3",
		Role:     domain.RoleSummary,
		Metadata: map[string]string{"memories_harvested": "0"},
	}
	resModel, _ = m.handleCompactionFinished(compactionFinishedMsg{node: node0})
	res = resModel.(*Model)
	expected0 := "Branch compacted into Supernode."
	if res.Notification != expected0 {
		t.Errorf("expected notification %q, got %q", expected0, res.Notification)
	}

	// Case 4: Nil metadata
	nodeNil := &graph.Node{
		ID:   "super-4",
		Role: domain.RoleSummary,
	}
	resModel, _ = m.handleCompactionFinished(compactionFinishedMsg{node: nodeNil})
	res = resModel.(*Model)
	if res.Notification != expected0 {
		t.Errorf("expected notification %q, got %q", expected0, res.Notification)
	}
}

func TestConfirmOverlay_NoKeystrokeLeakageIntegration(t *testing.T) {
	tmpDir := t.TempDir()
	store, _ := storage.NewSQLiteStorage(filepath.Join(tmpDir, "vault.db"), "")
	g := graph.NewGraph()
	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, g, store, &providers.MockLLMProvider{}, "")

	// 1. Push a ConfirmOverlay onto ViewStack
	confirmed := false
	cancelled := false
	overlay := NewPruneConfirmOverlay(m.ViewStack, "node-abc", func() tea.Cmd {
		confirmed = true
		return nil
	}, func() tea.Cmd {
		cancelled = true
		return nil
	})
	m.ViewStack.Push(overlay)

	if m.ViewStack.Top().Name() != "confirm_prune" {
		t.Fatalf("expected top layer to be confirm_prune, got %q", m.ViewStack.Top().Name())
	}

	// 2. Type characters "hello" - should be absorbed by overlay and NOT enter m.TextInput!
	for _, ch := range "hello" {
		newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = *(newM.(*Model))
	}

	if m.TextInput.Value() != "" {
		t.Errorf("SECURITY/UX BUG: keystrokes leaked into TextInput during confirmation overlay! Got: %q", m.TextInput.Value())
	}
	if confirmed || cancelled {
		t.Errorf("neither confirmed nor cancelled should be triggered by 'hello'")
	}
	if m.ViewStack.Top().Name() != "confirm_prune" {
		t.Errorf("overlay should remain on top, got %q", m.ViewStack.Top().Name())
	}

	// 3. Type 'y' -> triggers confirm and pops overlay
	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = *(newM.(*Model))

	if !confirmed {
		t.Errorf("expected confirmed=true after 'y'")
	}
	if m.ViewStack.Top().Name() != "chat" {
		t.Errorf("expected overlay to pop back to chat, got %q", m.ViewStack.Top().Name())
	}
}

func TestViewStack_MapAndMemoriesLayers(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	dbPath := filepath.Join(tmpDir, "vault.db")

	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}

	g := graph.NewGraph()
	mockProvider := &providers.MockLLMProvider{ResponseContent: "OK"}
	cfg := config.NewDefaultConfig()
	m := NewModel(cfg, g, store, mockProvider, "")
	m.SetupMode = false

	// 1. Initial stack should have chat as root layer
	if m.ViewStack.Len() != 1 || m.ViewStack.Top().Name() != "chat" {
		t.Fatalf("expected initial ViewStack top to be 'chat' at depth 1, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}

	// 2. Open /map -> pushes MapLayer
	m.HandleCommand("/map")
	if m.ViewStack.Len() != 2 || m.ViewStack.Top().Name() != "map" {
		t.Fatalf("expected ViewStack top to be 'map' at depth 2, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}
	if m.ViewStack.Top().IsOverlay() {
		t.Errorf("map layer should not be an overlay")
	}

	// 3. Press 'esc' -> pops back to chat
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewStack.Len() != 1 || m.ViewStack.Top().Name() != "chat" {
		t.Fatalf("expected ViewStack top to return to 'chat' after esc, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}
	if m.ViewMode != ModeChat {
		t.Errorf("expected ViewMode to return to ModeChat, got %v", m.ViewMode)
	}

	// 4. Seed a memory and open /memories
	_ = store.SaveMemory(&storage.Memory{
		Key:      "test_key",
		Content:  "test summary",
		Scope:    storage.ScopeWorkspace,
		Category: storage.CategoryWorkflow,
	})
	m.HandleCommand("/memories")
	if m.ViewStack.Len() != 2 || m.ViewStack.Top().Name() != "memories" {
		t.Fatalf("expected ViewStack top to be 'memories' at depth 2, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}

	// 5. Press Enter to inspect memory card -> pushes memory_card overlay
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.ViewStack.Len() != 3 || m.ViewStack.Top().Name() != "memory_card" {
		t.Fatalf("expected ViewStack top to be 'memory_card' at depth 3, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}
	if !m.ViewStack.Top().IsOverlay() {
		t.Errorf("memory_card layer should be an overlay")
	}
	renderedView := m.View()
	if count := strings.Count(renderedView, "Card: test_key"); count != 1 {
		t.Fatalf("expected memory card to be rendered exactly once in View(), got %d occurrences:\n%s", count, renderedView)
	}

	// 6. Press esc -> pops back to memories deck
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewStack.Len() != 2 || m.ViewStack.Top().Name() != "memories" {
		t.Fatalf("expected ViewStack top to return to 'memories' at depth 2, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}

	// 7. Press esc again -> pops back to root chat
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.ViewStack.Len() != 1 || m.ViewStack.Top().Name() != "chat" {
		t.Fatalf("expected ViewStack top to return to 'chat' at depth 1, got %q (len %d)", m.ViewStack.Top().Name(), m.ViewStack.Len())
	}
	if m.ViewMode != ModeChat {
		t.Errorf("expected ViewMode to return to ModeChat, got %v", m.ViewMode)
	}
}

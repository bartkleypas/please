package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/storage"
	tea "github.com/charmbracelet/bubbletea"
)

func newTestConfigModel(t *testing.T) Model {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("PLEASE_CONFIG_DIR", tmpDir)
	store := storage.NewJSONLStorage(filepath.Join(tmpDir, "vault.jsonl"), "")
	g := graph.NewGraph()
	pacing := false
	cfg := config.NewDefaultConfig()
	if cfg.Client == nil {
		cfg.Client = &config.ClientConfig{}
	}
	cfg.Client.NaturalPacing = &pacing
	m := NewModel(cfg, g, store, &providers.MockLLMProvider{}, "")
	m.Width = 100
	m.Height = 32
	return m
}

func TestConfigLayer_NavigationModalEditAndRetireSubcommands(t *testing.T) {
	m := newTestConfigModel(t)

	// 1. Passing args to /config opens interactive ConfigLayer instead of mutating directly
	m.HandleCommand("/config temp 0.75")
	if m.Config.Server.Options != nil && m.Config.Server.Options.Temperature != nil {
		t.Fatalf("expected retired /config temp 0.75 not to mutate temperature directly, got %v", *m.Config.Server.Options.Temperature)
	}
	if m.ViewStack == nil || m.ViewStack.Top().Name() != "config" {
		t.Fatalf("expected ViewStack top to be 'config', got %v", m.ViewStack.Top())
	}
	if !strings.Contains(m.Notification, "interactive /config") {
		t.Errorf("expected migration notification, got %q", m.Notification)
	}

	layer := m.ViewStack.Top().(*ConfigLayer)
	if layer.cursor != 0 {
		t.Fatalf("expected initial cursor at 0, got %d", layer.cursor)
	}

	// 2. Arrow & Vim navigation (down, j, up, k, G, g)
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyDown})
	if layer.cursor != 1 {
		t.Errorf("down arrow: got cursor %d, want 1", layer.cursor)
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if layer.cursor != 2 {
		t.Errorf("vim j: got cursor %d, want 2", layer.cursor)
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyUp})
	if layer.cursor != 1 {
		t.Errorf("up arrow: got cursor %d, want 1", layer.cursor)
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if layer.cursor != 0 {
		t.Errorf("vim k: got cursor %d, want 0", layer.cursor)
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	if layer.cursor != len(layer.fields)-1 {
		t.Errorf("vim G: got cursor %d, want %d", layer.cursor, len(layer.fields)-1)
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if layer.cursor != 0 {
		t.Errorf("vim g: got cursor %d, want 0", layer.cursor)
	}

	// 3. Edit text field (model, cursor=0) via modal overlay
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.ViewStack.Top().Name() != "config_edit" {
		t.Fatalf("expected 'config_edit' overlay after Enter, got %q", m.ViewStack.Top().Name())
	}
	ov := m.ViewStack.Top().(*ConfigEditOverlay)
	ov.input.SetValue("qwen3.8:27b")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.ViewStack.Top().Name() != "config" {
		t.Fatalf("expected return to 'config' after save, got %q", m.ViewStack.Top().Name())
	}
	if m.Config.Server.Model != "qwen3.8:27b" {
		t.Errorf("expected model updated to qwen3.8:27b, got %q", m.Config.Server.Model)
	}

	// 4. Cancel edit with Esc without mutating
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	ov = m.ViewStack.Top().(*ConfigEditOverlay)
	ov.input.SetValue("should-not-apply")
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Config.Server.Model != "qwen3.8:27b" {
		t.Errorf("Esc should cancel edit without mutation, got %q", m.Config.Server.Model)
	}

	// 5. Edit enum field (sandbox) via option selector
	for i, f := range layer.fields {
		if f.Key == "sandbox" {
			layer.cursor = i
			break
		}
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}) // standard -> strict
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Config.Server.SandboxPolicy != "strict" {
		t.Errorf("expected sandbox updated to 'strict', got %q", m.Config.Server.SandboxPolicy)
	}

	// 6. Edit toggle field (bell) via option selector
	for i, f := range layer.fields {
		if f.Key == "bell" {
			layer.cursor = i
			break
		}
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyDown}) // on -> off
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Config.EnableBellOnTurnComplete() {
		t.Errorf("expected bell toggled off via modal overlay")
	}

	// 7. Secret redaction in both ConfigLayer and ConfigEditOverlay
	secret := "ultra-secret-vault-key-xyz"
	for i, f := range layer.fields {
		if f.Key == "key" {
			layer.cursor = i
			break
		}
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	ov = m.ViewStack.Top().(*ConfigEditOverlay)
	ov.input.SetValue(secret)
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Config.Server.EncryptionKey != secret {
		t.Fatalf("expected encryption key saved, got %q", m.Config.Server.EncryptionKey)
	}
	if strings.Contains(layer.View(100, 32), secret) {
		t.Fatalf("security violation: plaintext secret leaked in ConfigLayer.View")
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if strings.Contains(m.View(), secret) {
		t.Fatalf("security violation: plaintext secret leaked in ConfigEditOverlay.View")
	}
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})

	// 8. Exit ConfigLayer with q
	m, _ = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if m.ViewStack.Top().Name() != "chat" {
		t.Fatalf("expected return to 'chat' after q, got %q", m.ViewStack.Top().Name())
	}

	// 9. /help should not advertise individual /config subcommands
	m.HandleCommand("/help")
	if strings.Contains(m.ViewportOverride, "/config model") || strings.Contains(m.ViewportOverride, "/config temp") {
		t.Errorf("/help still lists retired /config subcommands:\n%s", m.ViewportOverride)
	}
}

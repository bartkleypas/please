package tui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/storage"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestChatViewport_NoSilentSoftWrapOrHiddenTailLines(t *testing.T) {
	cfg := config.NewDefaultConfig()
	g := graph.NewGraph()
	s := storage.NewJSONLStorage(filepath.Join(t.TempDir(), "vault.jsonl"), "")
	p := &providers.MockLLMProvider{}

	// Seed a conversation with long unwrapped tool JSON args, 200-char tool results,
	// tabs, emojis, and long unbreakable URLs.
	root := &graph.Node{ID: "0001-root", Role: domain.RoleSystem, Content: "System"}
	g.AddNode(root)
	parent := root.ID
	for i := 1; i <= 6; i++ {
		u := &graph.Node{
			ID:       fmt.Sprintf("0002-u%02d", i),
			ParentID: parent,
			Role:     domain.RoleUser,
			Content:  fmt.Sprintf("Check https://example.com/very/long/unbreakable/path/segment/%02d/%s", i, strings.Repeat("x", 90)),
		}
		g.AddNode(u)
		parent = u.ID

		a := &graph.Node{
			ID:       fmt.Sprintf("0003-a%02d", i),
			ParentID: parent,
			Role:     domain.RoleAssistant,
			Content:  fmt.Sprintf("\t🦉 Turn %02d reply with final sentinel TAIL_MARKER_%02d", i, i),
			ToolCalls: []domain.ToolCall{
				{
					ID:   fmt.Sprintf("call_%02d", i),
					Type: "function",
					Function: struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					}{
						Name:      "memory_store",
						Arguments: json.RawMessage(fmt.Sprintf(`{"category":"fact","key":"fact:long:%02d","content":"%s"}`, i, strings.Repeat("long_payload_", 12))),
					},
				},
			},
			Observations: []domain.ToolObservation{
				{
					ToolCallID: fmt.Sprintf("call_%02d", i),
					Result:     fmt.Sprintf("Stored memory %02d: %s", i, strings.Repeat("result_chunk_", 20)),
				},
			},
		}
		g.AddNode(a)
		parent = a.ID
	}

	m := NewModel(cfg, g, s, p, parent)
	// Trigger realistic terminal size + active notification + active thinking spinner
	res, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	mp := res.(*Model)
	mp.Notification = "Rewound to edit user turn."
	mp.IsThinking = true
	mp.CurrentStreamingContent = "Streaming final line STREAM_TAIL_VISIBLE_999"
	mp.updateViewportWithStreaming()

	// 1. Every rendered line inside ChatHistoryBuffer must fit within Viewport.Width (no silent soft-wrap!)
	for idx, line := range strings.Split(mp.ChatHistoryBuffer, "\n") {
		if w := lipgloss.Width(line); w > mp.Viewport.Width {
			t.Errorf("ChatHistoryBuffer line %d visual width %d exceeds Viewport.Width %d: %q",
				idx, w, mp.Viewport.Width, line)
		}
	}

	// 2. The final streaming sentinel must be visible inside Viewport.View() after GotoBottom()
	vpOut := mp.Viewport.View()
	if !strings.Contains(vpOut, "STREAM_TAIL_VISIBLE_999") {
		t.Errorf("expected streaming tail sentinel to be visible in Viewport.View(), got:\n%s", vpOut)
	}

	// 3. Full rendered View() must fit inside terminal height (no overflow beneath input gutter)
	fullView := mp.View()
	renderedLines := strings.Count(fullView, "\n") + 1
	if renderedLines > mp.Height {
		t.Errorf("full View() rendered %d lines, exceeding terminal height %d", renderedLines, mp.Height)
	}
}

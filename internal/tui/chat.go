package tui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/graph"
)

func (m *Model) renderNode(node *graph.Node) string {
	roleStyle := getRoleStyle(node.Role)

	prefix := string(node.Role)
	if node.Internal {
		prefix = "INTERNAL " + prefix
	}
	if node.Metadata != nil && node.Metadata["signat"] != "" {
		prefix = prefix + " " + node.Metadata["signat"]
	}
	if m.AuditMode {
		prefix = fmt.Sprintf("%s (%s)", prefix, node.ID)
	}
	wrapWidth := m.chatWrapWidth()

	var s strings.Builder
	s.WriteString(roleStyle.Render(prefix))
	s.WriteString(":\n")

	if len(node.Images) > 0 {
		var filenames []string
		for _, imgPath := range node.Images {
			filenames = append(filenames, filepath.Base(imgPath))
		}
		s.WriteString(helpStyle.Render(wrapText(fmt.Sprintf("  🖼️  [Images: %s]", strings.Join(filenames, ", ")), wrapWidth)))
		s.WriteString("\n")
	}

	// 1. Check for segments in metadata for chronological rendering
	var segments []struct {
		Content   string `json:"content"`
		Thought   string `json:"thought"`
		ToolCount int    `json:"tool_count,omitempty"`
	}
	if node.Role == domain.RoleAssistant && node.Metadata != nil && node.Metadata["segments"] != "" {
		_ = json.Unmarshal([]byte(node.Metadata["segments"]), &segments)
	}

	expanded := m.isThoughtExpanded(node.ID)

	if len(segments) > 0 {
		var totalThoughtChars int
		for _, seg := range segments {
			totalThoughtChars += len(strings.TrimSpace(seg.Thought))
		}

		if totalThoughtChars > 0 {
			if !expanded {
				s.WriteString(thoughtBadgeStyle.Render(fmt.Sprintf("▶ Thought Process (%d chars) • [Tab to expand]", totalThoughtChars)))
				s.WriteString("\n")
			} else {
				s.WriteString(thoughtBadgeStyle.Render(fmt.Sprintf("▼ Thought Process (%d chars) • [Tab to collapse]", totalThoughtChars)))
				s.WriteString("\n")
			}
		}

		tcCursor := 0
		for _, seg := range segments {
			if strings.TrimSpace(seg.Thought) != "" && expanded {
				s.WriteString(thoughtStyle.Render(wrapText(seg.Thought, wrapWidth)))
				s.WriteString("\n")
			}
			count := seg.ToolCount
			if count == 0 && tcCursor < len(node.ToolCalls) {
				count = 1
			}
			for k := 0; k < count && tcCursor < len(node.ToolCalls); k++ {
				call := node.ToolCalls[tcCursor]
				s.WriteString(markStyle.Render(wrapText(fmt.Sprintf("⚒️  Executing %s(%s)...", call.Function.Name, string(call.Function.Arguments)), wrapWidth)))
				s.WriteString("\n")

				if tcCursor < len(node.Observations) {
					obs := node.Observations[tcCursor]
					summary := obs.Result
					if len(summary) > 200 {
						summary = summary[:200] + "... (truncated)"
					}
					s.WriteString(helpStyle.Render(wrapText(fmt.Sprintf("  ✅ Result: %s", summary), wrapWidth)))
					s.WriteString("\n")
				}
				tcCursor++
			}
			if seg.Content != "" {
				cleanSeg, _ := engine.ExtractSignat(seg.Content)
				s.WriteString(wrapText(cleanSeg, wrapWidth))
				s.WriteString("\n")
			}
		}
		for ; tcCursor < len(node.ToolCalls); tcCursor++ {
			call := node.ToolCalls[tcCursor]
			s.WriteString(markStyle.Render(wrapText(fmt.Sprintf("⚒️  Executing %s(%s)...", call.Function.Name, string(call.Function.Arguments)), wrapWidth)))
			s.WriteString("\n")

			if tcCursor < len(node.Observations) {
				obs := node.Observations[tcCursor]
				summary := obs.Result
				if len(summary) > 200 {
					summary = summary[:200] + "... (truncated)"
				}
				s.WriteString(helpStyle.Render(wrapText(fmt.Sprintf("  ✅ Result: %s", summary), wrapWidth)))
				s.WriteString("\n")
			}
		}
	} else {
		// Fallback to non-segmented rendering
		trimmedThought := strings.TrimSpace(node.Thought)
		if trimmedThought != "" {
			if !expanded {
				s.WriteString(thoughtBadgeStyle.Render(fmt.Sprintf("▶ Thought Process (%d chars) • [Tab to expand]", len(trimmedThought))))
				s.WriteString("\n")
			} else {
				s.WriteString(thoughtBadgeStyle.Render(fmt.Sprintf("▼ Thought Process (%d chars) • [Tab to collapse]", len(trimmedThought))))
				s.WriteString("\n")
				s.WriteString(thoughtStyle.Render(wrapText(node.Thought, wrapWidth)))
				s.WriteString("\n")
			}
		}

		// 2. Render Tool Interleaving (Lanes B & C)
		for i, call := range node.ToolCalls {
			// Announce Action (Lane B)
			s.WriteString(markStyle.Render(wrapText(fmt.Sprintf("⚒️  Executing %s(%s)...", call.Function.Name, string(call.Function.Arguments)), wrapWidth)))
			s.WriteString("\n")

			// Render Observation if available (Lane C)
			if i < len(node.Observations) {
				obs := node.Observations[i]
				summary := obs.Result
				if len(summary) > 200 {
					summary = summary[:200] + "... (truncated)"
				}
				s.WriteString(helpStyle.Render(wrapText(fmt.Sprintf("  ✅ Result: %s", summary), wrapWidth)))
				s.WriteString("\n")
			}
		}

		// 3. Render Final Response (Lane D)
		if node.Content != "" {
			cleanContent, _ := engine.ExtractSignat(node.Content)
			s.WriteString(wrapText(cleanContent, wrapWidth))
			s.WriteString("\n")
		}
	}

	return s.String()
}

func (m *Model) isThoughtExpanded(nodeID string) bool {
	if m.ExpandedThoughts == nil {
		return !m.DefaultFoldThoughts
	}
	if expanded, ok := m.ExpandedThoughts[nodeID]; ok {
		return expanded
	}
	return !m.DefaultFoldThoughts
}

func (m *Model) chatWrapWidth() int {
	// historyBoxStyle adds 2 border cols + 2 horizontal padding cols = 4 cols.
	// Leave a 1-col safety margin so wide runes never trigger terminal soft-wrap.
	w := m.Width - 5
	if m.Width <= 0 {
		return 76
	}
	if w < 16 {
		return 16
	}
	return w
}

func (m *Model) updateViewportWithNode(node *graph.Node) {
	m.syncViewportDimensions()
	line := m.renderNode(node)
	m.ChatHistoryBuffer += line
	m.Viewport.SetContent(m.ChatHistoryBuffer)
	m.Viewport.GotoBottom()
	m.LastActivity = time.Now()
}

func (m *Model) updateViewportWithStreaming() {
	m.syncViewportDimensions()
	wrapWidth := m.chatWrapWidth()

	var s strings.Builder
	s.WriteString(botStyle.Render(string(domain.RoleAssistant)))
	s.WriteString(":\n")

	if m.CurrentStreamingThought != "" {
		s.WriteString(thoughtStyle.Render(wrapText(m.CurrentStreamingThought, wrapWidth)))
		s.WriteString("\n")
	}

	if m.CurrentStreamingContent != "" {
		s.WriteString(wrapText(m.CurrentStreamingContent, wrapWidth))
		s.WriteString("\n")
	}

	m.Viewport.SetContent(m.ChatHistoryBuffer + s.String())
	m.Viewport.GotoBottom()
}

func (m *Model) syncMapSelection() {
	var selectedID string
	if m.MapSelectionIndex >= 0 && m.MapSelectionIndex < len(m.MapNodeIDs) {
		selectedID = m.MapNodeIDs[m.MapSelectionIndex]
	}

	m.Viewport.SetContent(m.generateMapString())

	// Re-locate selected node in updated map slice to prevent cursor jumping
	if selectedID != "" {
		found := false
		for i, id := range m.MapNodeIDs {
			if id == selectedID {
				m.MapSelectionIndex = i
				found = true
				break
			}
		}
		if !found {
			// If node was pruned or removed, clamp gracefully
			if m.MapSelectionIndex >= len(m.MapNodeIDs) {
				m.MapSelectionIndex = len(m.MapNodeIDs) - 1
			}
		}
	} else {
		if m.MapSelectionIndex >= len(m.MapNodeIDs) {
			m.MapSelectionIndex = len(m.MapNodeIDs) - 1
		}
	}
	if m.MapSelectionIndex < 0 {
		m.MapSelectionIndex = 0
	}

	// Ensure selected node is in view
	if len(m.MapNodeIDs) > 0 {
		if m.MapSelectionIndex < m.Viewport.YOffset {
			m.Viewport.SetYOffset(m.MapSelectionIndex)
		} else if m.MapSelectionIndex >= m.Viewport.YOffset+m.Viewport.Height-2 {
			m.Viewport.SetYOffset(m.MapSelectionIndex - m.Viewport.Height + 3)
		}
	}
}

// navigateToNode handles jumping/selecting a specific node in the DAG.
// If the selected node is a User turn, it rewinds the active anchor to the
// node's ParentID (the preceding assistant turn or system prompt), pre-populates
// the input box with the user turn's content for editing, and restores any images.
// If the selected node is an Assistant/System/Tool turn, it sets the active anchor
// directly to that node and clears the input box for a fresh prompt.
func (m *Model) navigateToNode(node *graph.Node) {
	if node == nil {
		return
	}
	if node.Role == domain.RoleUser {
		m.CurrentID = node.ParentID
		m.TextInput.SetValue(node.Content)
		m.TextInput.CursorEnd()
		if len(node.Images) > 0 {
			m.PendingImages = append([]string(nil), node.Images...)
		} else {
			m.PendingImages = nil
		}
		m.Notification = "Rewound to edit user turn."
	} else {
		m.CurrentID = node.ID
		m.TextInput.Reset()
		m.PendingImages = nil
		m.Notification = fmt.Sprintf("Jumped to %s", node.ID)
	}
	if m.ViewStack != nil && m.ViewStack.Top() != nil && m.ViewStack.Top().Name() != "chat" {
		m.ViewStack.Pop()
	}
	m.updateViewportContent()
}

func (m *Model) updateViewportContent() {
	m.updateViewportContentPreservingOffset(-1)
}

func (m *Model) updateViewportContentPreservingOffset(savedOffset int) {
	if m.Manager == nil {
		return
	}
	m.syncViewportDimensions()
	var s strings.Builder

	path, err := m.Manager.GetPath(m.CurrentID)
	if err != nil || len(path) == 0 {
		s.WriteString("Welcome to Please. Start typing to begin the story...\n")
	} else {
		for _, node := range path {
			if node.Internal && !m.AuditMode {
				continue
			}
			s.WriteString(m.renderNode(node))
		}
	}

	m.ChatHistoryBuffer = s.String()
	m.Viewport.SetContent(m.ChatHistoryBuffer)
	if savedOffset >= 0 {
		m.Viewport.SetYOffset(savedOffset)
	} else {
		m.Viewport.GotoBottom()
	}
}

package tui

import (
	"strings"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/charmbracelet/lipgloss"
)

func getRoleStyle(role domain.Role) lipgloss.Style {
	switch role {
	case domain.RoleAssistant:
		return botStyle
	case domain.RoleTool:
		return markStyle
	case domain.RoleSystem:
		return titleStyle
	default:
		return userStyle
	}
}

// wrapText wraps text to fit strictly within width terminal display cells.
// It expands tabs to 4 spaces, measures visual width with lipgloss.Width (handling
// ANSI escapes and wide runes/emojis), and hard-breaks unbreakable tokens (URLs,
// paths, JSON payloads) so no line can silently soft-wrap inside a Bubble Tea viewport.
func wrapText(text string, width int) string {
	if width <= 0 {
		return text
	}

	lines := strings.Split(text, "\n")
	var wrapped strings.Builder

	for i, rawLine := range lines {
		line := strings.ReplaceAll(rawLine, "\t", "    ")
		if line == "" {
			if i < len(lines)-1 {
				wrapped.WriteString("\n")
			}
			continue
		}

		// Capture leading space indentation (clamped so content always has room)
		trimmed := strings.TrimLeft(line, " ")
		indent := line[:len(line)-len(trimmed)]
		if lipgloss.Width(indent) >= width-4 {
			indent = ""
		}
		indentWidth := lipgloss.Width(indent)

		words := strings.Fields(trimmed)
		if len(words) == 0 {
			if lipgloss.Width(line) > width {
				wrapped.WriteString(strings.Repeat(" ", width))
			} else {
				wrapped.WriteString(line)
			}
			if i < len(lines)-1 {
				wrapped.WriteString("\n")
			}
			continue
		}

		var lineBuilder strings.Builder
		lineBuilder.WriteString(indent)
		currentLineWidth := indentWidth

		for _, word := range words {
			wordWidth := lipgloss.Width(word)

			// If word fits on the current line, place it directly (with space if needed).
			if currentLineWidth > indentWidth && currentLineWidth+1+wordWidth <= width {
				lineBuilder.WriteByte(' ')
				lineBuilder.WriteString(word)
				currentLineWidth += 1 + wordWidth
				continue
			}

			// If we already have content on this line and word doesn't fit, break to a new line.
			if currentLineWidth > indentWidth {
				lineBuilder.WriteByte('\n')
				lineBuilder.WriteString(indent)
				currentLineWidth = indentWidth
			}

			// If the single word fits on a fresh indented line, emit it as-is.
			if currentLineWidth+wordWidth <= width {
				lineBuilder.WriteString(word)
				currentLineWidth += wordWidth
				continue
			}

			// Hard-break an oversized unbreakable token across lines by display cell width.
			for _, r := range word {
				rw := lipgloss.Width(string(r))
				if rw <= 0 {
					rw = 1
				}
				if currentLineWidth > indentWidth && currentLineWidth+rw > width {
					lineBuilder.WriteByte('\n')
					lineBuilder.WriteString(indent)
					currentLineWidth = indentWidth
				}
				lineBuilder.WriteRune(r)
				currentLineWidth += rw
			}
		}

		wrapped.WriteString(lineBuilder.String())
		if i < len(lines)-1 {
			wrapped.WriteString("\n")
		}
	}

	return wrapped.String()
}

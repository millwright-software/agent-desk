package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// HelpOverlay shows keyboard shortcuts in a modal
type HelpOverlay struct {
	Apollo       bool // the panels are showing: their keys, else the classic list's
	visible      bool
	width        int
	height       int
	scrollOffset int // Current scroll position for small screens
}

// NewHelpOverlay creates a new help overlay
func NewHelpOverlay() *HelpOverlay {
	return &HelpOverlay{}
}

// Show makes the help overlay visible
func (h *HelpOverlay) Show() {
	h.visible = true
	h.scrollOffset = 0
}

// Hide hides the help overlay
func (h *HelpOverlay) Hide() {
	h.visible = false
}

// IsVisible returns whether the help overlay is visible
func (h *HelpOverlay) IsVisible() bool {
	return h.visible
}

// SetSize sets the dimensions for centering
func (h *HelpOverlay) SetSize(width, height int) {
	h.width = width
	h.height = height
}

// Update handles messages for the help overlay
func (h *HelpOverlay) Update(msg tea.Msg) (*HelpOverlay, tea.Cmd) {
	if !h.visible {
		return h, nil
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "j", "down":
			h.scrollOffset++
			return h, nil
		case "k", "up":
			if h.scrollOffset > 0 {
				h.scrollOffset--
			}
			return h, nil
		case "ctrl+d", "pgdown":
			h.scrollOffset += 10
			return h, nil
		case "ctrl+u", "pgup":
			if h.scrollOffset > 10 {
				h.scrollOffset -= 10
			} else {
				h.scrollOffset = 0
			}
			return h, nil
		case "g":
			h.scrollOffset = 0
			return h, nil
		case "G":
			h.scrollOffset = 9999 // Will be clamped in View()
			return h, nil
		default:
			// Any other key closes the help overlay
			h.Hide()
		}
	}
	return h, nil
}

// View renders the help overlay: the panels' keys or the classic list's.
func (h *HelpOverlay) View() string {
	if !h.Apollo {
		return h.viewClassic()
	}
	return h.viewApollo()
}

// viewApollo is the help for the Apollo panels.
func (h *HelpOverlay) viewApollo() string {
	if !h.visible {
		return ""
	}

	// Define help sections
	sections := []struct {
		title string
		items [][2]string // [key, description]
	}{
		{
			title: "CONSOLES",
			items: [][2]string{
				{"Shift+Left/Right", "Previous / next console (MISSION, TRACK)"},
				{"` (backtick)", "Classic list and back (or start: agent-desk --classic)"},
				{"V", "Every lamp full size / quiet ones as one-line buttons"},
				{"C", "Color scheme for the selected session"},
				{"L", "Legend"},
				{"%", "Claude usage"},
			},
		},
		{
			title: "MOVING AROUND",
			items: [][2]string{
				{"Arrows / h j k l", "Move as laid out; Left/Right cross groups"},
				{"1-9", "Jump to a group"},
				{"gg", "Jump to the top"},
				{"Enter", "Attach; on a group title, open or close it"},
				{"Tab", "Open or close a group"},
				{"0 ! @ # $", "Show all / running / waiting / idle / errors"},
				{"/", "Search"},
			},
		},
		{
			title: "WORKING · NEARBY · AWAY",
			items: [][2]string{
				{"(working)", "An open lamp: in your Shift+Left/Right set"},
				{"c", "Expand or collapse the selected lamp (lit lamps start as one line)"},
				{"f", "Nearby: fold to a one-line button in its group"},
				{"s", "Away: snooze to a time, or Archive (last row)"},
				{"Enter on ▸", "Open a closed group or bay from the strip"},
				{"u", "Color mark: come back, parked, hold, none"},
			},
		},
		{
			title: "SESSIONS",
			items: [][2]string{
				{"n / N", "New session / quick new (auto name)"},
				{"o", "Sort in groups: manual, recent, busy"},
				{"Shift+Up/Down", "Move the session or group earlier / later"},
				{"K / J", "Same as Shift+Up/Down"},
				{"m", "Move the session to another group"},
				{"r", "Rename the session or group"},
				{"Shift+R", "Menu: a resume all not running, t restart tmux, s this session"},
				{"Esc", "Cancel a restart still waiting"},
				{"d / Ctrl+Z", "Delete (confirms) / undo delete"},
			},
		},
		{
			title: "GROUPS",
			items: [][2]string{
				{"g", "New group (on a group title: a subgroup)"},
				{"G", "New top-level group"},
			},
		},
		{
			title: "OTHER",
			items: [][2]string{
				{"S", "Settings"},
				{"Ctrl+R", "Reload from disk"},
				{"i", "Import tmux sessions"},
				{"q", "Quit"},
				{"?", "This help"},
			},
		},
		{
			// Keys that work INSIDE an attached session. agent-desk proxies the
			// PTY, so it sees these before tmux does.
			title: "WHILE ATTACHED",
			items: [][2]string{
				{"Ctrl+Q", "Back to the console"},
				{"Shift+Left/Right", "Previous / next open lamp in this group"},
				{"Shift+Up/Down", "The group above / below"},
				{"Option+S", "Snooze this session"},
				{"Option+M", "Cycle this session's mark (come back, parked, hold, idle, bright)"},
			},
		},
	}

	// Styles
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorAccent)

	sectionStyle := lipgloss.NewStyle().
		Foreground(ColorCyan).
		Bold(true)

	// Responsive dialog width: two columns when the screen has room, so
	// the whole key fits without scrolling.
	dialogWidth := 48
	twoCols := h.width >= 110
	if twoCols {
		dialogWidth = min(h.width-10, 124)
	}
	if h.width > 0 && h.width < dialogWidth+10 {
		dialogWidth = h.width - 10
		if dialogWidth < 35 {
			dialogWidth = 35
		}
	}
	keyWidth := 18
	if dialogWidth < 45 {
		keyWidth = 10 // Compact key column for small screens
	}
	colWidth := dialogWidth - 6 // the box's border and padding
	if twoCols {
		colWidth = (dialogWidth - 6 - 3) / 2
	}

	keyStyle := lipgloss.NewStyle().
		Foreground(ColorPurple).
		Width(keyWidth)

	descStyle := lipgloss.NewStyle().
		Foreground(ColorText).
		Width(max(10, colWidth-2-keyWidth))

	separatorStyle := lipgloss.NewStyle().Foreground(ColorBorder)
	versionStyle := lipgloss.NewStyle().
		Foreground(ColorComment).
		Italic(true)
	footerStyle := lipgloss.NewStyle().
		Foreground(ColorComment).
		Italic(true)
	scrollIndicatorStyle := lipgloss.NewStyle().
		Foreground(ColorYellow).
		Bold(true)

	// Each section as its own block of lines.
	var blocks [][]string
	total := 0
	for _, section := range sections {
		b := []string{sectionStyle.Render(section.title)}
		for _, item := range section.items {
			row := lipgloss.JoinHorizontal(lipgloss.Top, "  ", keyStyle.Render(item[0]), descStyle.Render(item[1]))
			b = append(b, strings.Split(row, "\n")...)
		}
		b = append(b, "")
		blocks = append(blocks, b)
		total += len(b)
	}

	// Build content as lines for scrolling support
	var lines []string

	lines = append(lines, titleStyle.Render("AGENT APOLLO KEYS"))
	lines = append(lines, "")

	if twoCols {
		// Fill the left column to about half, the rest on the right.
		// Split the sections, in order, where the taller column is shortest.
		cut, best, run := 0, total, 0
		for i := 0; i <= len(blocks); i++ {
			if tall := max(run, total-run); tall < best {
				cut, best = i, tall
			}
			if i < len(blocks) {
				run += len(blocks[i])
			}
		}
		var left, right []string
		for i, b := range blocks {
			if i < cut {
				left = append(left, b...)
			} else {
				right = append(right, b...)
			}
		}
		col := lipgloss.NewStyle().Width(colWidth)
		joined := lipgloss.JoinHorizontal(lipgloss.Top, col.Render(strings.Join(left, "\n")), "   ", col.Render(strings.Join(right, "\n")))
		lines = append(lines, strings.Split(joined, "\n")...)
	} else {
		for _, b := range blocks {
			lines = append(lines, b...)
		}
	}

	// Version info
	separatorWidth := dialogWidth - 8
	if separatorWidth < 20 {
		separatorWidth = 20
	}
	lines = append(lines, "")
	lines = append(lines, separatorStyle.Render(strings.Repeat("─", separatorWidth)))
	lines = append(lines, versionStyle.Render("Agent Apollo (Agent Desk v"+Version+")"))

	totalLines := len(lines)

	// Calculate available height for content (screen height minus dialog borders, padding, footer)
	// Dialog box has 2 lines for border (top/bottom) + 1 padding each side + 2 for footer area
	availableHeight := h.height - 8
	if availableHeight < 10 {
		availableHeight = 10
	}

	// Check if scrolling is needed
	needsScroll := totalLines > availableHeight

	// Clamp scroll offset
	maxScroll := totalLines - availableHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if h.scrollOffset > maxScroll {
		h.scrollOffset = maxScroll
	}
	if h.scrollOffset < 0 {
		h.scrollOffset = 0
	}

	// Build visible content
	var content strings.Builder

	if needsScroll {
		// Show scroll indicator at top if not at beginning
		if h.scrollOffset > 0 {
			content.WriteString(scrollIndicatorStyle.Render("▲ more above"))
			content.WriteString("\n")
			availableHeight-- // Account for indicator line
		}

		// Determine end index
		endIdx := h.scrollOffset + availableHeight
		if h.scrollOffset > 0 {
			// Leave room for bottom indicator if needed
			if endIdx < totalLines {
				availableHeight--
				endIdx = h.scrollOffset + availableHeight
			}
		}
		if endIdx > totalLines {
			endIdx = totalLines
		}

		// Render visible lines
		for i := h.scrollOffset; i < endIdx; i++ {
			content.WriteString(lines[i])
			if i < endIdx-1 {
				content.WriteString("\n")
			}
		}

		// Show scroll indicator at bottom if more content below
		if endIdx < totalLines {
			content.WriteString("\n")
			content.WriteString(scrollIndicatorStyle.Render("▼ more below"))
		}
	} else {
		// No scrolling needed, render all lines
		for i, line := range lines {
			content.WriteString(line)
			if i < len(lines)-1 {
				content.WriteString("\n")
			}
		}
	}

	// Footer with appropriate hint
	content.WriteString("\n\n")
	if needsScroll {
		content.WriteString(footerStyle.Render("j/k scroll • any other key to close"))
	} else {
		content.WriteString(footerStyle.Render("Press any key to close"))
	}

	// Wrap in dialog box
	box := DialogBoxStyle.
		Width(dialogWidth).
		Render(content.String())

	return centerInScreen(box, h.width, h.height)
}

// viewClassic is the classic list's help, as it was before the panels.
func (h *HelpOverlay) viewClassic() string {
	if !h.visible {
		return ""
	}

	// Define help sections
	sections := []struct {
		title string
		items [][2]string // [key, description]
	}{
		{
			title: "NAVIGATION",
			items: [][2]string{
				{"j / Down", "Move down"},
				{"k / Up", "Move up"},
				{"Ctrl+u/d", "Half page up/down"},
				{"Ctrl+f/b", "Full page up/down"},
				{"gg / G", "Jump to top/bottom"},
				{"h / Left", "Collapse / parent"},
				{"l / Right", "Expand / toggle"},
				{"1-9", "Jump to group"},
				{"[ / ]", "Resize sidebar"},
				{"Enter", "Attach / toggle"},
			},
		},
		{
			title: "SESSIONS",
			items: [][2]string{
				{"n", "New session"},
				{"N", "Quick create (auto name, smart defaults)"},
				{"r", "Rename session"},
				{"Shift+R", "Restart session"},
				{"d", "Delete session"},
				{"Ctrl+Z", "Undo delete"},
				{"m", "Move to group"},
				{"Shift+M", "Sweep idle sessions to Inactive group"},
				{"v", "Toggle preview mode (output/stats/both)"},
				{"u", "Cycle unread → parked → normal"},
				{"s", "Snooze until a time (wakes as unread)"},
				{"o", "Sort within groups: manual → recent → busy"},
				{"K / J", "Reorder up/down"},
				{"c", "Copy output to clipboard"},
				{"x", "Send output to session"},
			},
		},
		{
			title: "WORKTREES",
			items: [][2]string{
				{"W", "Finish worktree (merge + cleanup)"},
				{"O", "Worktree manager (remove orphans)"},
				{"n → w", "Create session in worktree"},
			},
		},
		{
			title: "GROUPS",
			items: [][2]string{
				{"g", "New group (context-aware: subgroup on group header)"},
				{"G", "New top-level group (always root)"},
				{"e", "Rename group"},
				{"d", "Delete group (confirms first)"},
				{"Tab", "Toggle expand"},
				{"Shift+Up/Down", "Move group or session up/down"},
				{"K / J", "Move up/down (same as Shift+Up/Down)"},
			},
		},
		{
			title: "SEARCH & FILTER",
			items: [][2]string{
				{"/", "Open search"},
				{"/waiting", "Filter waiting"},
				{"/running", "Filter running"},
				{"/idle", "Filter idle"},
			},
		},
		{
			title: "OTHER",
			items: [][2]string{
				{"S", "Settings"},
				{"Ctrl+R", "Reload from disk"},
				{"i", "Import tmux sessions"},
				{"q", "Quit"},
				{"?", "This help"},
			},
		},
		{
			// Keys that work INSIDE an attached session. agent-desk proxies the
			// PTY, so it sees these before tmux does.
			title: "WHILE ATTACHED",
			items: [][2]string{
				{"Ctrl+Q", "Detach back to this list"},
				{"Shift+Right", "Next live session (its name pops up for a second)"},
				{"Shift+Left", "Previous live session"},
				{"Shift+Down", "Next session waiting for you, down the list"},
				{"Shift+Up", "Previous session waiting for you, up the list"},
				{"", "All four skip sessions parked red with u"},
			},
		},
	}

	// Styles
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorAccent)

	sectionStyle := lipgloss.NewStyle().
		Foreground(ColorCyan).
		Bold(true)

	// Responsive dialog width
	dialogWidth := 48
	if h.width > 0 && h.width < dialogWidth+10 {
		dialogWidth = h.width - 10
		if dialogWidth < 35 {
			dialogWidth = 35
		}
	}
	keyWidth := 14
	if dialogWidth < 45 {
		keyWidth = 10 // Compact key column for small screens
	}

	keyStyle := lipgloss.NewStyle().
		Foreground(ColorPurple).
		Width(keyWidth)

	descStyle := lipgloss.NewStyle().
		Foreground(ColorText)

	separatorStyle := lipgloss.NewStyle().Foreground(ColorBorder)
	versionStyle := lipgloss.NewStyle().
		Foreground(ColorComment).
		Italic(true)
	footerStyle := lipgloss.NewStyle().
		Foreground(ColorComment).
		Italic(true)
	scrollIndicatorStyle := lipgloss.NewStyle().
		Foreground(ColorYellow).
		Bold(true)

	// Build content as lines for scrolling support
	var lines []string

	lines = append(lines, titleStyle.Render("KEYBOARD SHORTCUTS"))
	lines = append(lines, "")

	for i, section := range sections {
		lines = append(lines, sectionStyle.Render(section.title))
		for _, item := range section.items {
			line := "  " + keyStyle.Render(item[0]) + descStyle.Render(item[1])
			lines = append(lines, line)
		}
		if i < len(sections)-1 {
			lines = append(lines, "")
		}
	}

	// Version info
	separatorWidth := dialogWidth - 8
	if separatorWidth < 20 {
		separatorWidth = 20
	}
	lines = append(lines, "")
	lines = append(lines, separatorStyle.Render(strings.Repeat("─", separatorWidth)))
	lines = append(lines, versionStyle.Render("Agent Desk v"+Version))

	totalLines := len(lines)

	// Calculate available height for content (screen height minus dialog borders, padding, footer)
	// Dialog box has 2 lines for border (top/bottom) + 1 padding each side + 2 for footer area
	availableHeight := h.height - 8
	if availableHeight < 10 {
		availableHeight = 10
	}

	// Check if scrolling is needed
	needsScroll := totalLines > availableHeight

	// Clamp scroll offset
	maxScroll := totalLines - availableHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if h.scrollOffset > maxScroll {
		h.scrollOffset = maxScroll
	}
	if h.scrollOffset < 0 {
		h.scrollOffset = 0
	}

	// Build visible content
	var content strings.Builder

	if needsScroll {
		// Show scroll indicator at top if not at beginning
		if h.scrollOffset > 0 {
			content.WriteString(scrollIndicatorStyle.Render("▲ more above"))
			content.WriteString("\n")
			availableHeight-- // Account for indicator line
		}

		// Determine end index
		endIdx := h.scrollOffset + availableHeight
		if h.scrollOffset > 0 {
			// Leave room for bottom indicator if needed
			if endIdx < totalLines {
				availableHeight--
				endIdx = h.scrollOffset + availableHeight
			}
		}
		if endIdx > totalLines {
			endIdx = totalLines
		}

		// Render visible lines
		for i := h.scrollOffset; i < endIdx; i++ {
			content.WriteString(lines[i])
			if i < endIdx-1 {
				content.WriteString("\n")
			}
		}

		// Show scroll indicator at bottom if more content below
		if endIdx < totalLines {
			content.WriteString("\n")
			content.WriteString(scrollIndicatorStyle.Render("▼ more below"))
		}
	} else {
		// No scrolling needed, render all lines
		for i, line := range lines {
			content.WriteString(line)
			if i < len(lines)-1 {
				content.WriteString("\n")
			}
		}
	}

	// Footer with appropriate hint
	content.WriteString("\n\n")
	if needsScroll {
		content.WriteString(footerStyle.Render("j/k scroll • any other key to close"))
	} else {
		content.WriteString(footerStyle.Render("Press any key to close"))
	}

	// Wrap in dialog box
	box := DialogBoxStyle.
		Width(dialogWidth).
		Render(content.String())

	return centerInScreen(box, h.width, h.height)
}

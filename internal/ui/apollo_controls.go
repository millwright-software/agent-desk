package ui

// Agent Apollo's controls: everything on the console that is a button, the
// console's clock, the lamps' border styles, and the legend.
//
// Buttons are recorded where they are drawn, each frame, the same way the
// lamps are: a rectangle and what a click does. A click does what the key
// would, through the same handler, so a button never has a behavior of its
// own to drift from its key.

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/millwright-software/agent-desk/internal/session"
)

// apButton is a clickable rectangle on screen and what a click does.
type apButton struct {
	name       string // for tests and for knowing what was clicked
	x, y, w, h int
	act        func(h *Home) (tea.Model, tea.Cmd)
}

// apPart is a piece of a row being laid out, clickable when act is set.
type apPart struct {
	s    string
	name string
	act  func(h *Home) (tea.Model, tea.Cmd)
}

// apJoin lays parts side by side (top-aligned) from (x0, y0) and returns the
// row and a button for each clickable part, where it landed.
func apJoin(parts []apPart, x0, y0 int) (string, []apButton) {
	var blocks []string
	var buttons []apButton
	x := x0
	for _, p := range parts {
		w := lipgloss.Width(p.s)
		if p.act != nil {
			buttons = append(buttons, apButton{name: p.name, x: x, y: y0, w: w, h: lipgloss.Height(p.s), act: p.act})
		}
		blocks = append(blocks, p.s)
		x += w
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, blocks...), buttons
}

// apKey is a button that presses a key on the console.
func apKey(k string) func(h *Home) (tea.Model, tea.Cmd) {
	return func(h *Home) (tea.Model, tea.Cmd) {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if k == "enter" {
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		}
		return h.handleMainKey(msg)
	}
}

// apolloFilter shows only sessions in one state (the same filter the 0 ! @ #
// $ keys set); the same state again, or "", shows everything. A filter is a
// view of sessions.
func (h *Home) apolloFilter(st session.Status) (tea.Model, tea.Cmd) {
	if h.statusFilter == st {
		st = ""
	}
	h.statusFilter = st
	h.rebuildFlatItems()
	h.saveUIState()
	return h, nil
}

// apolloGoToGroup selects a group's own row (from the poll in the header).
func (h *Home) apolloGoToGroup(path string) (tea.Model, tea.Cmd) {
	for i, it := range h.flatItems {
		if it.Type == session.ItemTypeGroup && it.Path == path {
			h.cursor = i
		}
	}
	return h, nil
}

// --------------------------------------------------------------- the blink

// apolloBlinkMsg is the console's own clock: every half second it steps the
// selection's march, redraws the ages, and saves the open and folded lamps
// when they changed.
type apolloBlinkMsg struct{}

const apolloBlinkEvery = 500 * time.Millisecond // the selection's march

// apMarch is the selection's outline: heavy white dashes that shift one
// step each tick, like marching ants. lipgloss repeats each edge's runes
// along it, so two runes in swapped order are the two steps.
func apMarch(step bool) lipgloss.Border {
	h, v := "━╍", "┃╏"
	if step {
		h, v = "╍━", "╏┃"
	}
	return lipgloss.Border{Top: h, Bottom: h, Left: v, Right: v,
		TopLeft: "┏", TopRight: "┓", BottomLeft: "┗", BottomRight: "┛"}
}

func apolloBlinkCmd() tea.Cmd {
	return tea.Tick(apolloBlinkEvery, func(time.Time) tea.Msg { return apolloBlinkMsg{} })
}

// ----------------------------------------------------------- the borders

// Lamp bezels: solid for a lamp that is lit or marked, dashed for idle,
// dotted for put away (snoozed or archived). All with rounded corners.
var (
	apBorderDashed = lipgloss.Border{Top: "╌", Bottom: "╌", Left: "╎", Right: "╎",
		TopLeft: "╭", TopRight: "╮", BottomLeft: "╰", BottomRight: "╯"}
	apBorderDotted = lipgloss.Border{Top: "┈", Bottom: "┈", Left: "┊", Right: "┊",
		TopLeft: "╭", TopRight: "╮", BottomLeft: "╰", BottomRight: "╯"}
)

// apBezel is the border a lamp gets for its word.
func apBezel(word string) lipgloss.Border {
	switch word {
	case "IDLE":
		return apBorderDashed
	case "SNZ", "STOW":
		return apBorderDotted
	}
	return lipgloss.RoundedBorder()
}

// ------------------------------------------------------------- the legend

// apolloLegendLines is the key to the console, shown above it while the
// LEGEND button (or L) is on.
func (h *Home) apolloLegendLines(w int) []string {
	lamp := func(word string, c lipgloss.Color, lit bool) string {
		face := lipgloss.NewStyle().Foreground(c).Bold(true).Padding(0, 1)
		if lit {
			face = face.Background(c).Foreground(apInk)
		}
		return lipgloss.NewStyle().Border(apBezel(word)).BorderForeground(c).Render(face.Render(word))
	}
	say := func(s string) string { return lipgloss.NewStyle().Foreground(apWhite).Render(s) }
	row1 := lipgloss.JoinHorizontal(lipgloss.Center,
		lamp("RUN", apAmber, true), say(" running   "),
		lamp("WAIT", apGreen, true), say(" waiting on you   "),
		lamp("ERR", apRed, true), say(" error (the agent died)   "),
		lamp("IDLE", apDim, false), say(" idle, dashed   "),
		lamp("SNZ", apDim, false), say(" put away, dotted"),
	)
	row2 := lipgloss.JoinHorizontal(lipgloss.Center,
		lamp("UNREAD", apGreen, false), say(" marked to come back to   "),
		lamp("PARK", apRed, false), say(" parked   "),
		lamp("HOLD", apBlue, false), say(" on hold   "),
		say("double border = selected"),
	)
	dim := lipgloss.NewStyle().Foreground(apLine)
	words := say("Panel words: ") + lipgloss.NewStyle().Foreground(apGreen).Bold(true).Render("GO") + say(" something running  ") +
		lipgloss.NewStyle().Foreground(apAmber).Bold(true).Render("HOLD") + say(" something waits on you  ") +
		lipgloss.NewStyle().Foreground(apRed).Bold(true).Render("NO-GO") + say(" an error  ") +
		lipgloss.NewStyle().Foreground(apDim).Bold(true).Render("STBY") + say(" all quiet")
	var clicks []string
	for _, l := range apWrapPlain("Top bar: the consoles, and errors when there are any (click: errors only) · "+
		"Working: an open lamp (in Shift+←/→) · Nearby: f folds it to a button · Away: s snoozes or archives it; closed groups and bays wait in the strip at the bottom (Enter opens) · a lamp selects, again attaches · the buttons below press their key · (x) after a name is its hotkey", w-4) {
		clicks = append(clicks, dim.Render(l))
	}
	body := strings.Join(append([]string{row1, row2, words}, clicks...), "\n")
	return apolloPanel(apTitle("LEGEND", false), "L or click LEGEND to close", apLine, body, w)
}

// ------------------------------------------------------- header and footer

// apChip is a footer button: its key in amber, its word in white.
func apChip(key, word string) string {
	return lipgloss.NewStyle().Background(apWell).Foreground(apAmber).Bold(true).Render(" "+key) +
		lipgloss.NewStyle().Background(apWell).Foreground(apWhite).Render(" "+word+" ")
}

// apolloChips is the footer's row of buttons for the console showing.
func (h *Home) apolloChips(width int) (string, []apButton) {
	type chip struct {
		key, word, name string
		act             func(h *Home) (tea.Model, tea.Cmd)
	}
	var chips []chip
	legend := "LEGEND"
	if h.apolloLegend {
		legend = "LEGEND ✓"
	}
	{
		// Most used first: a narrow window drops from the end.
		chips = []chip{
			{"⏎", "ATTACH", "attach", apKey("enter")},
			{"s", "SNOOZE", "snooze", apKey("s")},
			{"u", "MARK", "mark", apKey("u")},
			{"o", "SORT " + strings.ToUpper(h.sortMode.String()), "sort", apKey("o")},
			{"n", "NEW", "new", apKey("n")},
			{"c", "EXPAND", "collapse", apKey("c")},
			{"f", "FOLD", "fold", apKey("f")},
			{"V", map[bool]string{true: "COMPACT", false: "FULL"}[h.apolloFull], "full", apKey("V")},
			{"L", legend, "legend", apKey("L")},
			{"%", "USAGE", "usage-chip", apolloToggleUsage},
			{"/", "SEARCH", "search", apKey("/")},
			{"?", "HELP", "help", apKey("?")},
			{"⇧↑↓", "MOVE", "", nil},
			{"⇧←→", "CONSOLE", "", nil},
		}
	}
	var parts []apPart
	used := 0
	for i, c := range chips {
		s := apChip(c.key, c.word)
		if c.act == nil { // a key with no button: say it plainly
			s = lipgloss.NewStyle().Foreground(apLine).Render(c.key + " " + strings.ToLower(c.word))
		}
		gap := ""
		if i > 0 {
			gap = " "
		}
		if used+lipgloss.Width(gap+s) > width {
			continue // a later, shorter one may still fit
		}
		if gap != "" {
			parts = append(parts, apPart{s: gap})
		}
		parts = append(parts, apPart{s: s, name: c.name, act: c.act})
		used += lipgloss.Width(gap + s)
	}
	return apJoin(parts, 0, 0)
}

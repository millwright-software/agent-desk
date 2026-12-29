package ui

// Agent Apollo: the home screen as a mission-control console.
//
// Two consoles share one header (the console tabs and errors) and one DSKY
// line, and all of them draw from the same flat list the normal view uses, so
// the cursor, Enter and every action key mean what they always meant. Only
// the picture and the arrow keys differ. `A` steps through the consoles and
// round again. Shift+Left and Shift+Right step both ways.
//
//	MISSION  a lamp per session behind a rounded bezel, a panel per group
//	TRACK    a trajectory board: a line per session, as long as it has been still
//
// Each console returns its lines and a slot for every selectable item (its
// place on an abstract grid). One key handler walks those slots, so adding a
// console is one function.

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/millwright-software/agent-desk/internal/session"
)

// The console palette: phosphor green and amber, a caution red, gray-blue
// panel lines, off-white engraved labels, and the ink that sits on a lit lamp.
var (
	apAmber = lipgloss.Color("#FFB000")
	apGreen = lipgloss.Color("#3DFF7A")
	apRed   = lipgloss.Color("#FF4B3A")
	apBlue  = lipgloss.Color("#5AA9FF")
	apLine  = lipgloss.Color("#6B7C8C")
	apDim   = lipgloss.Color("#48535E")
	apInk   = lipgloss.Color("#0B0F12")
	apWhite = lipgloss.Color("#F2EFE4")
	apWell  = lipgloss.Color("#171C21") // an unlit lamp's face
	apSel   = lipgloss.Color("#2B3742") // the selected row
)

// The consoles, in the order A steps through them.
const (
	apViewMission = iota
	apViewTrack
	apViewCount
)

// The two consoles: MISSION (lamps in group panels) and TRACK (a line per
// session).
var apViewNames = [apViewCount]string{"MISSION", "TRACK"}

const (
	apTileInner = 14              // text cells on a lamp's face
	apTileW     = apTileInner + 4 // with a cell of padding each side and the bezel
	apTileGap   = 1               // between lamps
	apTileH     = 4               // bezel, the name, the state line, bezel
)

// apSlot is one selectable item's place on a console: its index in the flat
// list and where it sits on the console's grid, for the arrow keys.
//
// lane is the column of panels the slot sits in, on a console that lays
// panels side by side (0 elsewhere): up and down stay in their lane.
//
// x, y, w and h are where it is drawn, in cells, with y counted in the
// console's own lines (before scrolling): what a mouse click is tested against.
//
// block is the group the slot belongs to, numbered down
// the screen: where left and right go when the row has nothing on that side.
type apSlot struct {
	idx, row, col, lane, block int
	x, y, w, h                 int
	strip                      bool // a button in MISSION's strip of closed groups and bays
}

// apBody is what a console hands back: its lines, its slots, and the lines
// the selection occupies (so a long console can keep it on screen).
type apBody struct {
	lines        []string
	slots        []apSlot
	selLo, selHi int
}

// apGroup is one group (or stowage bay) of the flat list, as the consoles
// see it.
type apGroup struct {
	head      int   // flat index of its group or fold row; -1 if sessions precede any
	items     []int // flat indexes of its sessions, in list order
	title     string
	word      string // GO, HOLD, NO-GO, STBY, or a bay's next wake
	wordColor lipgloss.Color
	note      string // what to say where its lamps would be, when none show
	level     int    // nesting depth: 0 for a root group, 1 for a group inside it
	key       string // the number key that jumps to it (root groups 1-9), else ""
}

// apolloGroups cuts the flat list into groups.
func (h *Home) apolloGroups(now time.Time) []apGroup {
	var out []apGroup
	for p := 0; p < len(h.flatItems); {
		it := h.flatItems[p]
		g := apGroup{head: p, wordColor: apDim, note: "no sessions on this console"}
		first := p + 1
		switch it.Type {
		case session.ItemTypeGroup:
			g.title = strings.ToUpper(strings.ReplaceAll(it.Path, "/", " / "))
			g.level = it.Level
			if n := h.apolloRootNum(it.Path); n >= 1 && n <= 9 {
				g.key = fmt.Sprint(n)
			}
			if it.Group != nil {
				g.word, g.wordColor = apolloGoNoGo(it.Group.Sessions)
				if !it.Group.Expanded {
					g.note = fmt.Sprintf("stowed  ·  %d sessions", h.groupTree.LiveSessionCountForGroup(it.Path))
				}
			}
		case session.ItemTypeSnoozeFold:
			g.title = fmt.Sprintf("SNOOZED · %d", it.SnoozedCount)
			if it.Path == session.ArchiveFoldKey {
				g.title = fmt.Sprintf("ARCHIVED · %d", it.SnoozedCount)
			} else if !it.SnoozeNextWake.IsZero() {
				g.word = "NEXT " + strings.ToUpper(session.FormatSnoozeUntil(it.SnoozeNextWake, now))
			}
			g.note = "bay closed"
		default:
			g.head, g.title, first = -1, "UNASSIGNED", p
		}
		e := first
		for ; e < len(h.flatItems) && h.flatItems[e].Type == session.ItemTypeSession; e++ {
			g.items = append(g.items, e)
		}
		out = append(out, g)
		p = e
	}
	return out
}

// apolloLamp is a session's lamp: its word, its color, and whether the lamp
// is lit (filled) or only outlined.
func apolloLamp(inst *session.Instance) (string, lipgloss.Color, bool) {
	// A "come back" mark never hides a lit lamp: when you reply the agent
	// runs (amber), and when it finishes it is bright green again, the mark
	// still underneath for when you leave it.
	if inst.Flag == session.FlagUnread {
		switch inst.GetStatusThreadSafe() {
		case session.StatusRunning:
			return "RUN", apAmber, true
		case session.StatusWaiting:
			return "WAIT", apGreen, true
		case session.StatusError:
			return "ERR", apRed, true
		}
	}
	switch inst.Flag {
	case session.FlagSnoozed:
		return "SNZ", apDim, false
	case session.FlagArchived:
		return "STOW", apDim, false
	case session.FlagParkedRed:
		return "PARK", apRed, false
	case session.FlagParkedBlue:
		return "HOLD", apBlue, false
	case session.FlagUnread:
		return "UNREAD", apGreen, false
	}
	switch inst.GetStatusThreadSafe() {
	case session.StatusRunning:
		return "RUN", apAmber, true
	case session.StatusWaiting:
		return "WAIT", apGreen, true
	case session.StatusError:
		return "ERR", apRed, true
	}
	return "IDLE", apDim, false
}

// apQuiet reports the lamp words that should recede.
func apQuiet(word string) bool { return word == "IDLE" || word == "SNZ" || word == "STOW" }

// apAge is how long since a session last moved, or its wake time if snoozed.
func apAge(inst *session.Instance, now time.Time) string {
	if inst.Flag == session.FlagSnoozed && !inst.SnoozeUntil.IsZero() {
		return strings.TrimSpace(session.FormatSnoozeUntil(inst.SnoozeUntil, now))
	}
	return strings.TrimSpace(columnAge(inst.GetLastActivityTime(), now))
}

// apolloGoNoGo polls a group: NO-GO on any error, HOLD when a session waits
// on the operator, GO while something runs, STBY when all is quiet.
func apolloGoNoGo(sessions []*session.Instance) (string, lipgloss.Color) {
	run, wait, bad := 0, 0, 0
	for _, s := range sessions {
		if s.Flag.IsFolded() {
			continue
		}
		switch s.GetStatusThreadSafe() {
		case session.StatusRunning:
			run++
		case session.StatusWaiting:
			wait++
		case session.StatusError:
			bad++
		}
	}
	switch {
	case bad > 0:
		return "NO-GO", apRed
	case wait > 0:
		return "HOLD", apAmber
	case run > 0:
		return "GO", apGreen
	}
	return "STBY", apDim
}

// apolloPanel wraps body in a rounded console panel. title is drawn into the
// top edge as given (already styled); right is an optional word at the far
// end of that edge.
func apolloPanel(title, right string, rightColor lipgloss.Color, body string, width int) []string {
	ls := lipgloss.NewStyle().Foreground(apLine)
	t := " " + title + ls.Render(" ")
	r := ""
	if right != "" {
		r = " " + right + " "
	}
	if lipgloss.Width(t)+lipgloss.Width(r)+4 > width {
		r = ""
	}
	if over := lipgloss.Width(t) + 4 - width; over > 0 {
		t = ansi.Truncate(t, max(1, lipgloss.Width(t)-over), "")
	}
	fill := max(0, width-4-lipgloss.Width(t)-lipgloss.Width(r))
	lines := []string{
		ls.Render("╭─") + t + ls.Render(strings.Repeat("─", fill)) +
			lipgloss.NewStyle().Foreground(rightColor).Bold(true).Render(r) + ls.Render("─╮"),
	}
	inner := max(0, width-4)
	for _, line := range strings.Split(body, "\n") {
		if lipgloss.Width(line) > inner {
			line = ansi.Truncate(line, inner, "")
		}
		pad := inner - lipgloss.Width(line)
		lines = append(lines, ls.Render("│")+" "+line+strings.Repeat(" ", pad)+" "+ls.Render("│"))
	}
	return append(lines, ls.Render("╰"+strings.Repeat("─", max(0, width-2))+"╯"))
}

// apTitle styles a panel title; a selected one is shown as a lit plate.
func apTitle(s string, selected bool) string {
	if selected {
		return lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true).Render(" " + s + " ")
	}
	return lipgloss.NewStyle().Foreground(apWhite).Bold(true).Render(s)
}

// apReadout is a DSKY-style register: an engraved label over lit digits.

// ---------------------------------------------------------------- MISSION

// apolloTile draws one lamp: the session's name over its state and age.
func (h *Home) apolloTile(it session.Item, selected bool, now time.Time) string {
	inst := it.Session
	word, c, lit := apolloLamp(inst)

	label := strings.ToUpper(inst.Title)
	if it.IsSubSession {
		label = "↳" + label
	}
	// One line for the name, cut short with an ellipsis, so more lamps fit
	// on a screen.
	l1 := truncateToWidth(label, apTileInner, "…")

	age := apAge(inst, now)
	if lipgloss.Width(word)+1+lipgloss.Width(age) > apTileInner {
		age = ""
	}
	state := word + strings.Repeat(" ", apTileInner-lipgloss.Width(word)-lipgloss.Width(age)) + age

	face := lipgloss.NewStyle().Width(apTileInner+2).Padding(0, 1).Foreground(c)
	if lit {
		face = face.Background(c).Foreground(apInk).Bold(true)
		// Lit and steady: no flash, no pulse (a pulse read as jitter).
	} else if apQuiet(word) {
		face = face.Foreground(apLine)
	}

	bezel := lipgloss.NewStyle().Border(apBezel(word)).BorderForeground(c)
	if !lit && apQuiet(word) {
		bezel = bezel.BorderForeground(apDim)
	}
	// The selection: a heavy white dashed outline that marches every half
	// second, never off, so it is easy to find.
	if selected {
		bezel = lipgloss.NewStyle().Border(apMarch(h.apolloSelOff)).BorderForeground(apWhite)
	}
	return bezel.Render(face.Render(l1) + "\n" + face.Render(state))
}

// apolloSlimTile is a lamp on one line (the c key): the name and how long
// since it was active, the fill saying the state as the full lamp's does,
// no state word. Selected: white, as a selected button is.
func (h *Home) apolloSlimTile(it session.Item, selected bool, now time.Time) string {
	inst := it.Session
	word, c, lit := apolloLamp(inst)
	name := strings.ToUpper(inst.Title)
	if it.IsSubSession {
		name = "↳" + name
	}
	age := strings.TrimSpace(columnAge(inst.GetLastActivityTime(), now))
	if inst.Flag == session.FlagSnoozed {
		age = apAge(inst, now)
	}
	room := apTileW - 2 - 1 - lipgloss.Width(age)
	name = truncateToWidth(name, max(4, room), "…")
	gap := max(1, apTileW-2-lipgloss.Width(name)-lipgloss.Width(age))
	face := lipgloss.NewStyle().Background(apWell).Foreground(c)
	switch {
	case selected:
		face = lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true)
	case lit:
		face = lipgloss.NewStyle().Background(c).Foreground(apInk).Bold(true)
	case apQuiet(word):
		face = face.Foreground(apLine)
	}
	return face.Render(" " + name + strings.Repeat(" ", gap) + age + " ")
}

// apCompactable: a session shown as a one-line tag in compact MISSION:
// anything not lit (running, waiting, error) and not marked unread.
func apCompactable(inst *session.Instance) bool {
	word, _, lit := apolloLamp(inst)
	return !lit && word != "UNREAD"
}

// apolloAsButton decides lamp or button for one session. A lamp opens by
// itself; it never closes by itself (leaving a session and finding it
// collapsed is jarring). So: a session that is lit, marked unread, or that
// has been attached to becomes a lamp and stays one; f folds it to a button,
// and a folded one opens again by itself when it next waits on you or errs.
// f on a button opens it.
func (h *Home) apolloAsButton(inst *session.Instance) bool {
	if h.apolloOpened == nil {
		h.apolloOpened, h.apolloFolded = map[string]bool{}, map[string]time.Time{}
	}
	if at, folded := h.apolloFolded[inst.ID]; folded {
		st := inst.GetStatusThreadSafe()
		needs := st == session.StatusError ||
			(st == session.StatusWaiting && (inst.GetWaitingSince().After(at) || inst.GetLastActivityTime().After(at)))
		if !needs {
			return true
		}
		delete(h.apolloFolded, inst.ID) // it needs you again: open by itself
		h.apolloOpened[inst.ID] = true
		h.apolloViewDirty = true
		return false
	}
	if !apCompactable(inst) && !h.apolloOpened[inst.ID] {
		h.apolloOpened[inst.ID] = true // open now, and staying open
		h.apolloViewDirty = true
	}
	return !h.apolloOpened[inst.ID]
}

// apolloOpen marks a session's lamp open (you attached to it).
func (h *Home) apolloOpen(id string) {
	if h.apolloOpened == nil {
		h.apolloOpened, h.apolloFolded = map[string]bool{}, map[string]time.Time{}
	}
	delete(h.apolloFolded, id)
	h.apolloOpened[id] = true
	h.apolloViewDirty = true
}

// apolloFoldToggle is f on the selected session: fold a lamp, open a button.
func (h *Home) apolloFoldToggle() {
	if h.cursor >= len(h.flatItems) || h.flatItems[h.cursor].Session == nil {
		return
	}
	inst := h.flatItems[h.cursor].Session
	if h.apolloAsButton(inst) {
		h.apolloOpen(inst.ID)
		return
	}
	delete(h.apolloOpened, inst.ID)
	h.apolloFolded[inst.ID] = time.Now()
	h.apolloViewDirty = true
}

// apolloLampsSaved is the open and folded lamps for the UI state, kept to
// sessions that still exist.
func (h *Home) apolloLampsSaved() ([]string, map[string]string) {
	live := map[string]bool{}
	h.instancesMu.RLock()
	for _, s := range h.instances {
		live[s.ID] = true
	}
	h.instancesMu.RUnlock()
	keep := func(id string) bool { return live[id] || len(live) == 0 } // sessions not loaded yet: keep all
	var opened []string
	for id, on := range h.apolloOpened {
		if on && keep(id) {
			opened = append(opened, id)
		}
	}
	sort.Strings(opened)
	folded := map[string]string{}
	for id, at := range h.apolloFolded {
		if keep(id) {
			folded[id] = at.Format(time.RFC3339)
		}
	}
	return opened, folded
}

// apolloLampsRestore puts them back.
func (h *Home) apolloLampsRestore(opened []string, folded map[string]string) {
	h.apolloOpened, h.apolloFolded = map[string]bool{}, map[string]time.Time{}
	for _, id := range opened {
		h.apolloOpened[id] = true
	}
	for id, at := range folded {
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			h.apolloFolded[id] = t
		}
	}
}

// apolloTag is a quiet session as a one-line button, a lamp's width: an
// LED (dark for idle, red parked, blue on hold), the name, the age at the
// right. Lit white when selected.
func (h *Home) apolloTag(it session.Item, selected bool, now time.Time) string {
	inst := it.Session
	word, c, _ := apolloLamp(inst)
	name := strings.ToUpper(inst.Title)
	if it.IsSubSession {
		name = "↳" + name
	}
	age := apAge(inst, now)
	room := apTileW - 2 - 2 - 1 - lipgloss.Width(age) // the padding, the LED and its space, the gap before the age
	name = truncateToWidth(name, max(4, room), "…")
	gap := max(1, apTileW-2-2-lipgloss.Width(name)-lipgloss.Width(age))

	face := lipgloss.NewStyle().Background(apWell)
	led := face.Foreground(apDim).Render("●")
	text := face.Foreground(apLine)
	switch {
	case selected: // steady white: a selection never goes dark
		face = lipgloss.NewStyle().Background(apWhite)
		led = face.Foreground(apInk).Render("●")
		text = face.Foreground(apInk).Bold(true)
	case word == "PARK" || word == "HOLD":
		led = face.Foreground(c).Render("●")
		text = face.Foreground(c)
	}
	return face.Render(" ") + led + face.Render(" ") + text.Render(name) + face.Render(strings.Repeat(" ", gap)) +
		text.Render(age) + face.Render(" ")
}

// apolloMission is the lamp console: a panel per group, side by side when
// the terminal is wide.
func (h *Home) apolloMission(now time.Time, w int) apBody {
	// One group per row, each the full width, its lamps running across. The
	// stacking below still takes more columns if this ever goes above one.
	across := 1
	pw := w / across
	cols := max(1, (pw-4+apTileGap)/(apTileW+apTileGap))
	dim := lipgloss.NewStyle().Foreground(apDim)

	type built struct {
		lines        []string
		slots        []apSlot // row and col relative to the panel
		selLo, selHi int
		navRows      int
	}
	var panels []built
	var stowed []apGroup // closed groups and bays: the strip at the bottom
	for _, g := range h.apolloGroups(now) {
		if h.apolloClosed(g) {
			stowed = append(stowed, g)
			continue
		}
		var b built
		if g.head >= 0 {
			b.slots = append(b.slots, apSlot{idx: g.head, x: 0, y: 0, w: pw, h: 1})
		}
		// Compact: a lamp that is lit (running, waiting, error) or marked
		// unread stays a lamp; the rest are one-line [NAME AGE] buttons under
		// them, since they are not active. V shows every lamp full.
		full, tags := g.items, []int(nil)
		if !h.apolloFull {
			full = nil
			for _, idx := range g.items {
				if h.apolloAsButton(h.flatItems[idx].Session) {
					tags = append(tags, idx)
				} else {
					full = append(full, idx)
				}
			}
		}
		// Lit lamps are one line (name and age) unless that lamp has been
		// expanded with c; c works on one lamp at a time. A row holding an
		// expanded lamp is as tall as it.
		var rows []string
		lampLines := 0
		for i := 0; i < len(full); i += cols {
			rh := 1
			for j := i; j < i+cols && j < len(full); j++ {
				if h.apolloExpanded[h.flatItems[full[j]].Session.ID] {
					rh = apTileH
				}
			}
			var tiles []string
			for j := i; j < i+cols && j < len(full); j++ {
				if j > i {
					tiles = append(tiles, strings.Repeat(" ", apTileGap))
				}
				idx := full[j]
				th := 1
				if h.apolloExpanded[h.flatItems[idx].Session.ID] {
					th = apTileH
					tiles = append(tiles, h.apolloTile(h.flatItems[idx], idx == h.cursor, now))
				} else {
					tiles = append(tiles, h.apolloSlimTile(h.flatItems[idx], idx == h.cursor, now))
				}
				y := 1 + lampLines
				b.slots = append(b.slots, apSlot{idx: idx, row: 1 + i/cols, col: 2 + (j-i)*(apTileW+apTileGap),
					x: 2 + (j-i)*(apTileW+apTileGap), y: y, w: apTileW, h: th})
				if idx == h.cursor {
					b.selLo, b.selHi = y, y+th
				}
			}
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, tiles...))
			lampLines += rh
		}
		lampRows := len(rows)
		// The quiet ones as a strip of fixed-width one-line buttons with an
		// LED, in the lamps' own columns.
		var tagLines []string
		for i := 0; i < len(tags); i += cols {
			var cells []string
			for j := i; j < i+cols && j < len(tags); j++ {
				if j > i {
					cells = append(cells, strings.Repeat(" ", apTileGap))
				}
				idx := tags[j]
				cells = append(cells, h.apolloTag(h.flatItems[idx], idx == h.cursor, now))
				li, x := len(tagLines), 2+(j-i)*(apTileW+apTileGap)
				b.slots = append(b.slots, apSlot{idx: idx, row: 1 + lampRows + li, col: x,
					x: x, y: 1 + lampLines + li, w: apTileW, h: 1})
				if idx == h.cursor {
					b.selLo = 1 + lampLines + li
					b.selHi = b.selLo + 1
				}
			}
			tagLines = append(tagLines, strings.Join(cells, ""))
		}
		rows = append(rows, tagLines...)
		body := dim.Render(g.note)
		if len(rows) > 0 {
			body = strings.Join(rows, "\n")
		}
		b.lines = apolloPanel(apTitle(g.title, g.head >= 0 && g.head == h.cursor)+apKeyTag(g.key), g.word, g.wordColor, body, pw)
		if g.head >= 0 && g.head == h.cursor {
			b.selLo, b.selHi = 0, len(b.lines)
		}
		b.navRows = 1 + lampRows + len(tagLines)
		panels = append(panels, b)
	}

	// Masonry: each panel goes into the column that is shortest so far, so a
	// short panel never leaves a hole beside a tall one. The order still reads
	// left to right, top down. Slots take their screen line as their row, so
	// the arrows move by what is next to what on screen.
	var out apBody
	blank := strings.Repeat(" ", pw)
	stacks := make([][]string, across)
	for i, b := range panels {
		k := 0
		for c := 1; c < across; c++ {
			if len(stacks[c]) < len(stacks[k]) {
				k = c
			}
		}
		top := len(stacks[k])
		if b.selHi > 0 {
			out.selLo, out.selHi = top+b.selLo, top+b.selHi
		}
		for _, sl := range b.slots {
			out.slots = append(out.slots, apSlot{idx: sl.idx, row: top + sl.y, col: k*pw + sl.col, lane: k, block: i,
				x: k*pw + sl.x, y: top + sl.y, w: sl.w, h: sl.h})
		}
		stacks[k] = append(stacks[k], b.lines...)
	}
	tall := 0
	for _, c := range stacks {
		tall = max(tall, len(c))
	}
	for l := 0; l < tall; l++ {
		var sb strings.Builder
		for _, c := range stacks {
			if l < len(c) {
				sb.WriteString(c[l])
			} else {
				sb.WriteString(blank)
			}
		}
		out.lines = append(out.lines, sb.String())
	}
	navBase := len(out.lines) + 1 // the strip's line, below a blank one
	h.apolloStrip(&out, stowed, navBase, w, pw, len(panels))
	return out
}

// apolloClosed reports a group or bay that is closed: it goes in the strip
// at the bottom instead of taking a panel (a closed group taking the
// top-left panel wasted the best spot).
func (h *Home) apolloClosed(g apGroup) bool {
	if g.head < 0 || len(g.items) > 0 || g.head >= len(h.flatItems) {
		return false
	}
	switch it := h.flatItems[g.head]; it.Type {
	case session.ItemTypeGroup:
		return it.Group != nil && !it.Group.Expanded
	case session.ItemTypeSnoozeFold:
		return true
	}
	return false
}

// apolloStrip draws the closed groups and bays as one line of buttons
// under the panels (wrapping when it must): "▸ INACTIVE 11 · ▸ SNOOZED 10,
// NEXT 9A". Enter or a click opens one; it comes back as a panel in its
// place in the order.
func (h *Home) apolloStrip(out *apBody, stowed []apGroup, navBase, w, pw, blocks int) {
	if len(stowed) == 0 {
		return
	}
	dim := lipgloss.NewStyle().Foreground(apLine)
	out.lines = append(out.lines, "")
	line, x, row := " ", 1, 0
	y := len(out.lines)
	for i, g := range stowed {
		label := g.title
		if it := h.flatItems[g.head]; it.Type == session.ItemTypeGroup && h.groupTree != nil {
			label = fmt.Sprintf("%s %d", g.title, h.groupTree.LiveSessionCountForGroup(it.Path))
		}
		if g.word != "" {
			label += " · " + g.word
		}
		face := lipgloss.NewStyle().Background(apWell).Foreground(apWhite)
		if g.head == h.cursor {
			face = lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true)
		}
		label = truncateToWidth(label, max(4, w-8-lipgloss.Width(apKeyTag(g.key))), "…")
		chip := face.Render(" ▸ "+label+" ") + apKeyTag(g.key)
		cw := lipgloss.Width(chip)
		if x > 1 && x+2+cw > w {
			out.lines = append(out.lines, line)
			line, x, row = " ", 1, row+1
		}
		if x > 1 {
			line += dim.Render("  ")
			x += 2
		}
		out.slots = append(out.slots, apSlot{idx: g.head, row: navBase + row, col: x, lane: min(x/max(pw, 1), max(0, w/max(pw, 1)-1)),
			block: blocks + i, x: x, y: y + row, w: cw, h: 1, strip: true})
		if g.head == h.cursor {
			out.selLo, out.selHi = y+row, y+row+1
		}
		line += chip
		x += cw
	}
	out.lines = append(out.lines, line)
}

// ------------------------------------------------------------------ TRACK

// apTrackTicks are the trajectory board's time marks, in minutes.
var apTrackTicks = []struct {
	label string
	min   float64
}{{"NOW", 0}, {"1m", 1}, {"5m", 5}, {"15m", 15}, {"1h", 60}, {"6h", 360}, {"1d", 1440}, {"3d", 4320}, {"1w", 10080}}

// apTrackX places a duration on a log scale across plotW cells: now at the
// left edge, a week or more at the right.
func apTrackX(d time.Duration, plotW int) int {
	m := d.Minutes()
	if m < 0 {
		m = 0
	}
	f := math.Log1p(m) / math.Log1p(10080)
	if f > 1 {
		f = 1
	}
	return int(f * float64(plotW-1))
}

// apolloTrack is the trajectory board: one line per session, with a bar
// running from now to its last real turn, on a log time axis. A short bar is
// fresh work; a long one has gone cold. Sessions keep the list's own order
// and shape: groups nest, and a sub-session sits under its parent.
func (h *Home) apolloTrack(now time.Time, w int) apBody {
	inner := w - 4
	const chipW, ageW = 8, 6
	titleW := min(max(14, inner/4), 32)
	gutter := 2 + chipW + 1 + titleW + 1
	plotW := max(10, inner-gutter-ageW)
	dim := lipgloss.NewStyle().Foreground(apDim)

	// The axis, and the columns its marks fall on.
	tick := make(map[int]bool)
	labels := []rune(strings.Repeat(" ", plotW))
	rule := []rune(strings.Repeat("─", plotW))
	for _, t := range apTrackTicks {
		x := apTrackX(time.Duration(t.min*float64(time.Minute)), plotW)
		tick[x] = true
		rule[x] = '┬'
		at := min(x, plotW-len(t.label)) // the last mark's label ends at the edge
		for i, r := range t.label {
			if at+i >= 0 && at+i < plotW && labels[at+i] == ' ' {
				labels[at+i] = r
			}
		}
	}
	pad := strings.Repeat(" ", gutter)
	body := []string{
		pad + lipgloss.NewStyle().Foreground(apWhite).Render(string(labels)),
		pad + lipgloss.NewStyle().Foreground(apLine).Render(string(rule)),
	}

	var out apBody
	navRow := 0
	for gi, g := range h.apolloGroups(now) {
		// The group's own line: its name, a rule, its GO / NO-GO word.
		name := lipgloss.NewStyle().Foreground(apWhite).Bold(true).Render(g.title)
		if g.head >= 0 && g.head == h.cursor {
			name = lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true).Render(" " + g.title + " ")
			out.selLo, out.selHi = len(body)+1, len(body)+2
		}
		indent := strings.Repeat("  ", g.level)
		line := indent + lipgloss.NewStyle().Foreground(g.wordColor).Render("●") + " " + name + apKeyTag(g.key) + " "
		tail := ""
		if g.word != "" {
			tail = " " + lipgloss.NewStyle().Foreground(g.wordColor).Bold(true).Render(g.word)
		}
		if len(g.items) == 0 {
			tail = " " + dim.Render(g.note) + tail
		}
		fill := max(1, inner-lipgloss.Width(line)-lipgloss.Width(tail))
		body = append(body, line+dim.Render(strings.Repeat("╌", fill))+tail)
		if g.head >= 0 {
			out.slots = append(out.slots, apSlot{idx: g.head, row: navRow, col: 0, block: gi, x: 0, y: len(body), w: w, h: 1})
			navRow++
		}

		last := func(idx int) time.Time { return h.flatItems[idx].Session.GetLastActivityTime() }
		for n, idx := range g.items {
			inst := h.flatItems[idx].Session
			word, c, lit := apolloLamp(inst)
			selected := idx == h.cursor
			x := plotW - 1
			if t := last(idx); !t.IsZero() {
				x = apTrackX(now.Sub(t), plotW)
			}

			chip := lipgloss.NewStyle().Background(apWell).Foreground(c).Bold(true)
			barColor := c
			if lit {
				chip = lipgloss.NewStyle().Background(c).Foreground(apInk).Bold(true)
			} else if apQuiet(word) {
				chip = chip.Foreground(apLine).Bold(false)
				barColor = apDim
			}
			glyph := "○"
			switch {
			case word == "RUN":
				glyph = "◆"
			case word == "ERR":
				glyph = "✕"
			case lit:
				glyph = "●"
			case word == "UNREAD":
				glyph = "•"
			case word == "PARK" || word == "HOLD":
				glyph = "▪"
			}
			// The tree: a branch for each session, a deeper one for a
			// sub-session, closed off on the group's last line.
			branch := "├ "
			if n == len(g.items)-1 {
				branch = "└ "
			}
			if h.flatItems[idx].IsSubSession {
				branch = "│ └ "
				if n == len(g.items)-1 {
					branch = "  └ "
				}
			}
			title := indent + branch + inst.Title
			titleStyle := lipgloss.NewStyle().Foreground(apWhite)
			mark := "  "
			blip := lipgloss.NewStyle().Foreground(c).Bold(true).Render(glyph)
			switch {
			case selected:
				titleStyle = lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true)
				mark = lipgloss.NewStyle().Foreground(apWhite).Bold(true).Render("▶ ")
				blip = lipgloss.NewStyle().Background(apWhite).Foreground(apInk).Bold(true).Render(glyph)
				out.selLo, out.selHi = len(body)+1, len(body)+2
			case apQuiet(word):
				titleStyle = lipgloss.NewStyle().Foreground(apLine)
				blip = lipgloss.NewStyle().Foreground(apLine).Render(glyph)
			}
			rest := make([]rune, 0, plotW)
			for i := x + 1; i < plotW; i++ {
				if tick[i] {
					rest = append(rest, '┊')
				} else {
					rest = append(rest, ' ')
				}
			}
			body = append(body, mark+chip.Width(chipW).Align(lipgloss.Center).Render(word)+" "+
				titleStyle.Width(titleW).Render(truncateToWidth(title, titleW, "…"))+" "+
				lipgloss.NewStyle().Foreground(barColor).Render(strings.Repeat("━", x))+blip+dim.Render(string(rest))+
				lipgloss.NewStyle().Foreground(apAmber).Width(ageW).Align(lipgloss.Right).Render(apAge(inst, now)))
			out.slots = append(out.slots, apSlot{idx: idx, row: navRow, col: 0, block: gi, x: 0, y: len(body), w: w, h: 1})
			navRow++
		}
	}
	legend := lipgloss.NewStyle().Foreground(apAmber).Render("◆ running") + "   " +
		lipgloss.NewStyle().Foreground(apGreen).Render("● waiting on you") + "   " +
		lipgloss.NewStyle().Foreground(apLine).Render("○ idle") + "   " +
		lipgloss.NewStyle().Foreground(apRed).Render("✕ error") + "   " +
		lipgloss.NewStyle().Foreground(apGreen).Render("• unread") + "   " +
		lipgloss.NewStyle().Foreground(apBlue).Render("▪ parked") + "   " +
		dim.Render("a short bar is fresh, a long bar has gone cold")
	body = append(body, "", "  "+legend)
	out.lines = apolloPanel(apTitle("TRAJECTORY · TIME SINCE EACH SESSION LAST MOVED", false),
		"SORT "+strings.ToUpper(h.sortMode.String())+" · o CHANGES", apAmber, strings.Join(body, "\n"), w)
	return out
}

// ------------------------------------------------------- keys and the frame

// apolloBody draws the current console.
func (h *Home) apolloBody(now time.Time) apBody {
	switch h.apolloView {
	case apViewTrack:
		return h.apolloTrack(now, h.width)
	}
	return h.apolloMission(now, h.width)
}

// apolloCycle steps A through the consoles, round and round.
func (h *Home) apolloCycle() { h.apolloStep(1) }

// apolloStep moves n consoles along.
func (h *Home) apolloStep(n int) {
	h.apolloView = ((h.apolloView+n)%apViewCount + apViewCount) % apViewCount
}

// apolloSaved and apolloRestore keep the chosen console across restarts:
// 1..N a console, 0 never chosen (MISSION).
// The numbers are 1 MISSION and 3 TRACK; any other saved number opens
// MISSION.
var apSavedNum = [apViewCount]int{1, 3}

func (h *Home) apolloSaved() int { return apSavedNum[h.apolloView] }

func (h *Home) apolloRestore(v int) {
	for view, n := range apSavedNum {
		if n == v {
			h.apolloView = view
		}
	}
}

// apolloKey moves the cursor across the current console's slots: left and
// right step through them in order, up and down go to the nearest slot on
// the next row. Everything else falls through to the normal keys, which act
// on the same cursor.
func (h *Home) apolloKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	dx, dy := 0, 0
	switch msg.String() {
	case "left", "h":
		dx = -1
	case "right", "l":
		dx = 1
	case "up", "k":
		dy = -1
	case "down", "j":
		dy = 1
	default:
		return false, nil
	}
	slots := h.apolloBody(time.Now()).slots
	if len(slots) == 0 {
		return true, nil
	}
	cur := 0
	for i, s := range slots {
		if s.idx == h.cursor {
			cur = i
			break
		}
	}
	// Move by what is on screen. Left and right go to the nearest slot on
	// that side: along the same row first, across into the next panel when
	// the row ends. Up and down go to the nearest row in the same lane of
	// panels, then the nearest column on it. Where the console is a single
	// column, left and right step through it in order.
	here := slots[cur]
	next, best := cur, -1
	// The strip is a row of its own: left and right walk along it and stop
	// at its ends, up leaves it for the panels; the panels' left and right
	// never land in it.
	if here.strip && dx != 0 {
		for i := cur + dx; i >= 0 && i < len(slots); i += dx {
			if slots[i].strip {
				next = i
				break
			}
		}
		h.cursor = slots[next].idx
		h.lastNavigationTime = time.Now()
		h.isNavigating = true
		return true, nil
	}
	// One group per row: left and right read the board in order, the next
	// lamp or the one before, on through the rows and into the next group
	// (the strip has its own walk, above).
	if dx != 0 && h.apolloView == apViewMission {
		for i := cur + dx; i >= 0 && i < len(slots); i += dx {
			if !slots[i].strip {
				next = i
				break
			}
		}
		h.cursor = slots[next].idx
		h.lastNavigationTime = time.Now()
		h.isNavigating = true
		return true, nil
	}
	if dx != 0 {
		for i, s := range slots {
			if s.strip || (dx > 0 && s.col <= here.col) || (dx < 0 && s.col >= here.col) {
				continue
			}
			score := absInt(s.row-here.row)*10000 + absInt(s.col-here.col)
			if best < 0 || score < best {
				next, best = i, score
			}
		}
		if best < 0 {
			// Nothing on that side of the row: go to the next group (right)
			// or the previous one (left), at its first slot.
			next = cur
			if dx > 0 {
				for i := cur + 1; i < len(slots); i++ {
					if slots[i].block != here.block && !slots[i].strip {
						next = i
						break
					}
				}
			} else {
				prev := -1
				for i := cur - 1; i >= 0; i-- {
					if slots[i].block != here.block {
						prev = slots[i].block
						for i > 0 && slots[i-1].block == prev {
							i--
						}
						next = i
						break
					}
				}
				if prev < 0 { // in the first group already: its first slot
					for next > 0 && slots[next-1].block == here.block {
						next--
					}
				}
			}
		}
	} else {
		for _, sameLane := range []bool{true, false} {
			for i, s := range slots {
				if (dy > 0 && s.row <= here.row) || (dy < 0 && s.row >= here.row) {
					continue
				}
				if sameLane && s.lane != here.lane {
					continue
				}
				score := absInt(s.row-here.row)*10000 + absInt(s.col-here.col)
				if best < 0 || score < best {
					next, best = i, score
				}
			}
			if best >= 0 {
				break
			}
		}
	}
	h.cursor = slots[next].idx
	h.lastNavigationTime = time.Now()
	h.isNavigating = true
	return true, nil
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// apolloHead is the top bar, one line: the consoles, an error count only
// when something errs (a click shows errors only), a filter in force (a
// click clears it), the clock.
//
//	AGENT APOLLO  MISSION TRACK │ ✕ 1 ERROR                                     14:02
func (h *Home) apolloHead(now time.Time) []string {
	w := h.width
	if h.apolloStart.IsZero() {
		h.apolloStart = now
	}
	bad := 0
	h.instancesMu.RLock()
	for _, s := range h.instances {
		if !s.Flag.IsFolded() && s.GetStatusThreadSafe() == session.StatusError {
			bad++
		}
	}
	h.instancesMu.RUnlock()

	dim := lipgloss.NewStyle().Foreground(apLine)
	sep := apPart{s: dim.Render("  │  ")}
	filter := func(st session.Status) func(h *Home) (tea.Model, tea.Cmd) {
		return func(h *Home) (tea.Model, tea.Cmd) { return h.apolloFilter(st) }
	}

	// Line 1: the name and the console tabs, then only what is wrong (an
	// error) or in force (a filter). Waiting and running are on the lamps.
	narrow := w < 120
	title := " AGENT APOLLO "
	if narrow {
		title = " APOLLO "
	}
	parts := []apPart{{s: lipgloss.NewStyle().Foreground(apWhite).Bold(true).Render(title)}}
	for v, name := range apViewNames {
		st := dim
		if v == h.apolloView {
			st = lipgloss.NewStyle().Background(apAmber).Foreground(apInk).Bold(true)
		}
		label := name
		if narrow && v != h.apolloView {
			label = name[:1]
		}
		view := v
		parts = append(parts, apPart{s: " "}, apPart{s: st.Render(" " + label + " "), name: "console:" + name,
			act: func(h *Home) (tea.Model, tea.Cmd) {
				h.apolloStep(view - h.apolloView)
				h.saveUIState()
				return h, nil
			}})
	}
	if !narrow {
		parts = append(parts, apPart{s: apKeyTag("⇧← ⇧→")})
	}
	if bad > 0 {
		st := lipgloss.NewStyle().Foreground(apRed).Bold(true)
		parts = append(parts, sep, apPart{s: st.Render(fmt.Sprintf("✕ %d ERROR", bad)) + apKeyTag("$"), name: "seg:err", act: filter(session.StatusError)})
	}
	if f := h.statusFilter; f != "" {
		parts = append(parts, sep, apPart{s: lipgloss.NewStyle().Background(apAmber).Foreground(apInk).Bold(true).Render(" ✕ "+strings.ToUpper(string(f))+" ONLY ") + apKeyTag("0"),
			name: "seg:clear", act: filter("")})
	}
	clock := dim.Render(now.Format("15:04") + " ")
	if w < 100 {
		clock = ""
	}
	line, buttons := apJoin(parts, 0, 0)
	pad := max(1, w-lipgloss.Width(line)-lipgloss.Width(clock))
	line += strings.Repeat(" ", pad) + clock
	if lipgloss.Width(line) > w {
		line = ansi.Truncate(line, w, "")
	}

	var kept []apButton
	for _, b := range buttons {
		if b.x+b.w <= w {
			kept = append(kept, b)
		}
	}
	h.apolloHeadButtons = kept
	return []string{line}
}

// apolloFoot is the shared bottom: the DSKY line for whatever is selected.
func (h *Home) apolloFoot() []string {
	verb, noun, detail := 16, h.cursor+1, "no selection"
	if h.cursor < len(h.flatItems) {
		it := h.flatItems[h.cursor]
		switch {
		case it.Type == session.ItemTypeSession && it.Session != nil:
			word, c, _ := apolloLamp(it.Session)
			parts := []string{
				lipgloss.NewStyle().Foreground(apWhite).Bold(true).Render(it.Session.Title),
				lipgloss.NewStyle().Foreground(c).Bold(true).Render(word),
				it.Session.Tool,
			}
			if fam := it.Session.ModelFamily(); fam != "" {
				parts = append(parts, "model "+fam)
			}
			if n := it.Session.RecentTurns(); n > 0 {
				parts = append(parts, fmt.Sprintf("%d turns today", n))
			}
			if p := it.Session.ProjectPath; p != "" {
				parts = append(parts, truncatePath(p, 40))
			}
			detail = strings.Join(parts, lipgloss.NewStyle().Foreground(apDim).Render("  ·  "))
		case it.Type == session.ItemTypeGroup && it.Group != nil:
			verb = 6
			detail = fmt.Sprintf("console %s  ·  %d sessions  ·  ENTER opens or stows it",
				strings.ToUpper(it.Group.Name), h.groupTree.LiveSessionCountForGroup(it.Group.Path))
		case it.Type == session.ItemTypeSnoozeFold:
			verb = 6
			detail = fmt.Sprintf("%d put away  ·  ENTER opens or closes the bay", it.SnoozedCount)
		}
	}
	reg := lipgloss.NewStyle().Foreground(apGreen).Bold(true)
	lab := lipgloss.NewStyle().Foreground(apWhite)
	dsky := lab.Render("VERB ") + reg.Render(fmt.Sprintf("%02d", verb)) + "  " +
		lab.Render("NOUN ") + reg.Render(fmt.Sprintf("%02d", noun)) + "   " + detail
	hints, chipButtons := h.apolloChips(h.width - 4)
	h.apolloFootButtons = nil
	for _, b := range chipButtons {
		b.x += 2 // after "│ "
		b.y = 2  // the second line inside the panel
		h.apolloFootButtons = append(h.apolloFootButtons, b)
	}
	// A caution takes the hint line: an error first (it clears itself after
	// five seconds), then a standing warning or notice.
	caution := func(tag string, c lipgloss.Color, text string) string {
		return lipgloss.NewStyle().Background(c).Foreground(apInk).Bold(true).Render(" "+tag+" ") + " " +
			lipgloss.NewStyle().Foreground(c).Bold(true).Render(text)
	}
	switch {
	case h.apolloNotice != "" && time.Since(h.apolloNoticeAt) < 8*time.Second:
		hints = caution("DONE", apGreen, h.apolloNotice)
		h.apolloFootButtons = nil
	case h.err != nil:
		hints = caution("OPR ERR", apRed, h.err.Error())
		h.apolloFootButtons = nil
	case h.storageWarning != "":
		hints = caution("CAUTION", apAmber, h.storageWarning)
		h.apolloFootButtons = nil
	case h.watcherWarning != "":
		hints = caution("CAUTION", apAmber, h.watcherWarning)
		h.apolloFootButtons = nil
	case h.bannerMsg() != "":
		hints = caution("NOTICE", apAmber, h.bannerMsg())
		h.apolloFootButtons = nil
	}
	body := dsky + "\n" + hints
	// The top edge carries the Claude usage line; a click opens the panel.
	usage := h.apolloUsageLine(time.Now())
	t, r := " "+apTitle("DSKY", false)+" ", " "+usage+" "
	if lipgloss.Width(t)+lipgloss.Width(r)+4 <= h.width {
		h.apolloFootButtons = append(h.apolloFootButtons, apButton{name: "usage", x: h.width - 2 - lipgloss.Width(r), y: 0,
			w: lipgloss.Width(r), h: 1, act: apolloToggleUsage})
	}
	return apolloPanel(apTitle("DSKY", false), usage, apLine, body, h.width)
}

// apolloToggleUsage opens or closes the usage panel.
func apolloToggleUsage(h *Home) (tea.Model, tea.Cmd) {
	h.apolloUsageOpen = !h.apolloUsageOpen
	return h, nil
}

// apWrapPlain wraps plain text to width cells at spaces, breaking a word
// that is longer than a line (a file name) rather than cutting it off.
func apWrapPlain(text string, width int) []string {
	width = max(8, width)
	var out []string
	line := ""
	for _, word := range strings.Fields(text) {
		for lipgloss.Width(word) > width {
			if line != "" {
				out, line = append(out, line), ""
			}
			r := []rune(word)
			out = append(out, string(r[:width]))
			word = string(r[width:])
		}
		if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > width {
			out, line = append(out, line), ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// renderApollo draws the whole screen: head, the current console fitted to
// the room left with the selection kept in view, and the DSKY line.
func (h *Home) renderApollo() string {
	now := time.Now()
	head, foot := h.apolloHead(now), h.apolloFoot()
	h.apolloHeadLen = len(head)
	place := func(midLen int) {
		footY := len(head) + midLen
		h.apolloButtons = h.apolloButtons[:0]
		for _, b := range h.apolloHeadButtons {
			if b.y+b.h <= h.height {
				h.apolloButtons = append(h.apolloButtons, b)
			}
		}
		for _, b := range h.apolloFootButtons {
			b.y += footY
			if b.y+b.h <= h.height {
				h.apolloButtons = append(h.apolloButtons, b)
			}
		}
	}
	body := h.apolloBody(now)
	if h.apolloUsageOpen {
		usage := h.apolloUsageLines(now, h.width)
		body.lines = append(usage, body.lines...)
		for i := range body.slots {
			body.slots[i].y += len(usage)
		}
		body.selLo += len(usage)
		body.selHi += len(usage)
	}
	if h.apolloLegend {
		legend := h.apolloLegendLines(h.width)
		body.lines = append(legend, body.lines...)
		for i := range body.slots {
			body.slots[i].y += len(legend)
		}
		body.selLo += len(legend)
		body.selHi += len(legend)
	}
	mid := body.lines

	avail := max(1, h.height-len(head)-len(foot))
	apolloOff := 0
	if len(mid) > avail {
		// Keep the selection in the middle of the screen, so the board moves
		// with it a row at a time instead of jumping. At the top and the
		// bottom the board stops, and the selection moves toward the edge.
		// The "more above" / "more below" markers take the first and last
		// lines; a selection that would sit under one nudges the board.
		off := (body.selLo+body.selHi)/2 - avail/2
		off = max(min(off, len(mid)-avail), 0)
		if off > 0 && body.selLo < off+1 {
			off = max(0, body.selLo-1)
		}
		if off+avail < len(mid) && body.selHi > off+avail-1 {
			off = min(len(mid)-avail, body.selHi-(avail-1))
		}
		apolloOff = off
		above, below := off, len(mid)-off-avail
		mid = append([]string(nil), mid[off:off+avail]...)
		more := lipgloss.NewStyle().Foreground(apAmber)
		if above > 0 {
			mid[0] = more.Render(fmt.Sprintf(" ▲ %d more lines above", above))
		}
		if below > 0 {
			mid[len(mid)-1] = more.Render(fmt.Sprintf(" ▼ %d more lines below", below))
		}
	}
	// Where each slot landed on screen, for the mouse. Lines replaced by a
	// "more above/below" marker are not clickable.
	h.apolloHits = h.apolloHits[:0]
	lo, hi := apolloOff, apolloOff+len(mid)
	if apolloOff > 0 {
		lo++
	}
	if apolloOff+len(mid) < len(body.lines) {
		hi--
	}
	for _, s := range body.slots {
		y0, y1 := max(s.y, lo), min(s.y+s.h, hi)
		if s.h == 0 || y0 >= y1 {
			continue
		}
		h.apolloHits = append(h.apolloHits, apSlot{idx: s.idx, x: s.x, w: s.w,
			y: len(head) + y0 - apolloOff, h: y1 - y0, strip: s.strip})
	}

	// The DSKY sits at the bottom of the screen, like the console's own.
	for len(mid) < avail {
		mid = append(mid, "")
	}
	place(len(mid))

	all := append(append(head, mid...), foot...)
	return ensureExactHeight(strings.Join(all, "\n"), h.height)
}

// apolloModalOpen reports whether something is drawn over the console (the
// same list View checks before it draws the console).
func (h *Home) apolloModalOpen() bool {
	return h.setupWizard.IsVisible() || h.settingsPanel.IsVisible() || h.helpOverlay.IsVisible() ||
		h.search.IsVisible() || h.globalSearch.IsVisible() || h.newDialog.IsVisible() ||
		h.groupDialog.IsVisible() || h.confirmDialog.IsVisible() || h.geminiModelDialog.IsVisible() ||
		h.snoozeDialog.IsVisible() || h.colorSchemeDialog.IsVisible() || h.copilotRecoveryDialog != nil ||
		h.sessionPickerDialog.IsVisible() || h.worktreeFinishDialog.IsVisible() || h.worktreeManager.IsVisible()
}

// apolloClick handles the mouse on the console: a click selects what is
// under it, a click on what is already selected acts on it (attaches to a
// session, opens or stows a console), and the wheel steps the selection.
func (h *Home) apolloClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	h.apolloSelOff = false
	if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress {
		for _, b := range h.apolloButtons {
			if msg.X >= b.x && msg.X < b.x+b.w && msg.Y >= b.y && msg.Y < b.y+b.h {
				return b.act(h)
			}
		}
	}
	switch {
	case msg.Button == tea.MouseButtonWheelUp:
		h.apolloKey(tea.KeyMsg{Type: tea.KeyUp})
	case msg.Button == tea.MouseButtonWheelDown:
		h.apolloKey(tea.KeyMsg{Type: tea.KeyDown})
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		for _, s := range h.apolloHits {
			if msg.X < s.x || msg.X >= s.x+s.w || msg.Y < s.y || msg.Y >= s.y+s.h {
				continue
			}
			if s.idx == h.cursor || s.strip { // a strip button opens on one click
				h.cursor = s.idx
				return h.handleMainKey(tea.KeyMsg{Type: tea.KeyEnter})
			}
			h.cursor = s.idx
			break
		}
	}
	return h, nil
}

// apolloSnoozeMsg is Option+S out of an attach: the snooze picker for the
// session in front. sure says tmux itself named that session when the key
// was pressed; without it the home screen falls back to its own, slower
// record.
type apolloSnoozeMsg struct {
	inst *session.Instance
	sure bool
}

// apolloFrontOnExit resolves what tmux reported at the exit (the session the
// client was on) to an instance. Runs in the attach's command, off the UI
// thread, so it takes the instances lock.
//
// Three answers: a managed session and sure (tmux named it); the attached
// session and not sure (tmux did not answer, so the caller falls back); or
// nil, when tmux named a session Agent Apollo does not manage. That last one
// is a certain answer too, and the caller refuses rather than guess.
func (h *Home) apolloFrontOnExit(attached *session.Instance) (*session.Instance, bool) {
	ts := attached.GetTmuxSession()
	if ts == nil {
		return attached, false
	}
	return h.apolloInstanceForTmux(attached, ts.Name, ts.FrontOnExit())
}

func (h *Home) apolloInstanceForTmux(attached *session.Instance, attachedName, front string) (*session.Instance, bool) {
	switch {
	case front == "":
		return attached, false
	case front == attachedName:
		return attached, true
	}
	h.instancesMu.RLock()
	defer h.instancesMu.RUnlock()
	for _, inst := range h.instances {
		if t := inst.GetTmuxSession(); t != nil && t.Name == front {
			return inst, true
		}
	}
	return nil, true
}

// apTildePath shortens a path under the home folder to ~/…
func apTildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// apolloFrontSession is the session that was actually in front when an
// attach ended. Ctrl+b 1-6 inside an attach moves the terminal to another
// session without telling the attach; the home screen learns of it through
// lastNotifSwitchID, which this reads and clears.
func (h *Home) apolloFrontSession(attached *session.Instance, sure bool) *session.Instance {
	h.lastNotifSwitchMu.Lock()
	id := h.lastNotifSwitchID
	h.lastNotifSwitchID = ""
	h.lastNotifSwitchMu.Unlock()
	if sure {
		return attached // tmux already said which session was in front
	}
	if id != "" {
		h.instancesMu.RLock()
		front := h.instanceByID[id]
		h.instancesMu.RUnlock()
		if front != nil {
			return front
		}
	}
	return attached
}

// apolloReattach goes back into a session by ID, if it is still there.
func (h *Home) apolloReattach(id string) tea.Cmd {
	h.instancesMu.RLock()
	inst := h.instanceByID[id]
	h.instancesMu.RUnlock()
	if inst == nil || !inst.Exists() {
		return nil
	}
	cmd := h.attachSession(inst)
	if cmd != nil {
		h.isAttaching.Store(true)
	}
	return cmd
}

// apKeyTag is a hotkey shown in parentheses after a control's name, dimmed,
// so the keys can be learned from the screen. Empty for no key.
func apKeyTag(k string) string {
	if k == "" {
		return ""
	}
	return lipgloss.NewStyle().Foreground(apLine).Render(" (" + k + ")")
}

// apolloRootNum is the number key (1-9) that jumps to a root group: its
// place among the root groups in the list, as jumpToRootGroup counts. 0 if
// the path is not a root group in view.
func (h *Home) apolloRootNum(path string) int {
	n := 0
	for _, it := range h.flatItems {
		if it.Type == session.ItemTypeGroup && it.Level == 0 {
			n++
			if it.Path == path {
				return n
			}
		}
	}
	return 0
}

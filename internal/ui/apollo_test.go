package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/millwright-software/agent-desk/internal/session"
)

func apolloFleet() *Home {
	mk := func(id, title, group string, order int, st session.Status) *session.Instance {
		s := inst(id)
		s.Title, s.GroupPath, s.Order, s.Status, s.Tool = title, group, order, st, "claude"
		return s
	}
	list := []*session.Instance{
		mk("a", "api server", "web", 0, session.StatusRunning),
		mk("b", "web client", "web", 1, session.StatusWaiting),
		mk("c", "cache", "web", 2, session.StatusIdle),
		mk("d", "billing engine", "backend", 0, session.StatusWaiting),
		mk("e", "payment queue", "backend", 1, session.StatusError),
		mk("f", "invoice export", "backend", 2, session.StatusIdle),
		mk("g", "agent desk", "mobile", 0, session.StatusRunning),
		mk("h", "notes", "mobile", 1, session.StatusIdle),
		mk("i", "site", "mobile", 2, session.StatusIdle),
		mk("j", "admin tool", "mobile", 3, session.StatusIdle),
		mk("k", "old spike", "mobile", 4, session.StatusIdle),
	}
	list[2].Flag = session.FlagUnread
	list[7].Flag = session.FlagParkedBlue
	list[9].Snooze(time.Now().Add(72 * time.Hour))
	list[10].Archive()
	h := &Home{instances: list, apollo: true}
	h.groupTree = session.NewGroupTree(h.instances)
	h.rebuildFlatItems()
	return h
}

// Every console draws at any size without spilling past the terminal, fills
// exactly the height it is given, and gives every item of the list a slot.
func TestApolloRenderFits(t *testing.T) {
	for view := 0; view < apViewCount; view++ {
		for _, size := range [][2]int{{110, 40}, {80, 24}, {60, 20}, {200, 60}, {44, 12}, {150, 46}} {
			h := apolloFleet()
			h.width, h.height, h.apolloView = size[0], size[1], view
			slots := h.apolloBody(time.Now()).slots
			seen := map[int]bool{}
			for _, s := range slots {
				seen[s.idx] = true
			}
			if len(seen) != len(h.flatItems) {
				t.Errorf("%s %dx%d: %d of %d items have a slot", apViewNames[view], size[0], size[1], len(seen), len(h.flatItems))
			}
			for cur := 0; cur < len(h.flatItems); cur++ {
				h.cursor = cur
				lines := strings.Split(h.renderApollo(), "\n")
				if len(lines) != h.height {
					t.Fatalf("%s %dx%d cursor %d: %d lines, want %d", apViewNames[view], size[0], size[1], cur, len(lines), h.height)
				}
				for i, l := range lines {
					if w := lipgloss.Width(l); w > h.width {
						t.Fatalf("%s %dx%d cursor %d line %d: %d wide: %q", apViewNames[view], size[0], size[1], cur, i, w, ansi.Strip(l))
					}
				}
			}
		}
	}
	if os.Getenv("SHOW_APOLLO") != "" {
		for view := apViewTrack; view < apViewCount; view++ {
			h := apolloFleet()
			h.width, h.height, h.cursor, h.apolloView = 110, 34, 5, view
			t.Log("\n" + ansi.Strip(h.renderApollo()))
		}
	}
}

// On every console the arrows reach every item and never leave the list;
// other keys are left for the normal handlers. A steps through the consoles
// and out to the list.
func TestApolloKeys(t *testing.T) {
	key := func(h *Home, k string) bool {
		var msg tea.KeyMsg
		switch k {
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		handled, _ := h.apolloKey(msg)
		return handled
	}
	for view := 0; view < apViewCount; view++ {
		h := apolloFleet()
		h.width, h.height, h.apolloView = 110, 40, view
		slots := h.apolloBody(time.Now()).slots
		// Every item can be reached from the first with the four arrows.
		seen := map[int]bool{slots[0].idx: true}
		queue := []int{slots[0].idx}
		for len(queue) > 0 {
			at := queue[0]
			queue = queue[1:]
			for _, k := range []string{"left", "right", "up", "down"} {
				h.cursor = at
				key(h, k)
				if !seen[h.cursor] {
					seen[h.cursor] = true
					queue = append(queue, h.cursor)
				}
			}
		}
		if len(seen) != len(h.flatItems) {
			t.Errorf("%s: the arrows reach %d of %d items", apViewNames[view], len(seen), len(h.flatItems))
		}
		if key(h, "n") || key(h, "s") {
			t.Errorf("%s: action keys must fall through to the normal handlers", apViewNames[view])
		}
	}

	// MISSION is one group per row: right and left read the board in order,
	// the next lamp or the one before, on into the next group; down stays in
	// its panel.
	m := apolloFleet()
	m.width, m.height, m.apolloView = 110, 40, apViewMission
	at := func(id string) int {
		for i, it := range m.flatItems {
			if it.Session != nil && it.Session.ID == id {
				return i
			}
		}
		t.Fatalf("no session %s", id)
		return -1
	}
	slots := m.apolloBody(time.Now()).slots
	pos := map[int]int{}
	for i, sl := range slots {
		pos[sl.idx] = i
	}
	m.cursor = at("e")
	key(m, "right")
	if want := slots[pos[at("e")]+1].idx; m.cursor != want {
		t.Errorf("right from e should be the next slot in reading order, got item %d want %d", m.cursor, want)
	}
	key(m, "left")
	if m.cursor != at("e") {
		t.Errorf("left again should come straight back to e, got item %d", m.cursor)
	}
	m.cursor = at("d")
	key(m, "down")
	if m.cursor != at("f") {
		t.Errorf("down from d should stay in BACKEND and reach f, got item %d", m.cursor)
	}

	h := apolloFleet()
	var order []string
	for i := 0; i <= apViewCount; i++ {
		if h.apollo {
			order = append(order, apViewNames[h.apolloView])
		} else {
			order = append(order, "list")
		}
		h.apolloCycle()
	}
	if got := strings.Join(order, " "); got != "MISSION TRACK MISSION" {
		t.Errorf("A cycles %q", got)
	}
	if !h.apollo {
		t.Error("A stays on the panels")
	}
}

// The backtick flips between the panels and the classic list, both draw,
// the choice is saved, and the panel keys stay off the list.
// back to the list.
func TestApolloClassicSwitch(t *testing.T) {
	fleet := apolloFleet()
	h := NewHome() // with its dialogs, so the whole screen draws
	h.instances, h.groupTree = fleet.instances, fleet.groupTree
	h.initialLoading = false
	h.rebuildFlatItems()
	h.width, h.height = 140, 40
	press := func(k string) { h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	press("`")
	if h.apollo {
		t.Fatal("backtick should switch to the classic list")
	}
	if out := ansi.Strip(h.View()); strings.Contains(out, "AGENT DESK   MISSION") || !strings.Contains(out, "billing engine") {
		t.Errorf("the classic list should draw the sessions, not the panels:\n%s", out)
	}
	if st := h.uiStateNow(); !st.Classic {
		t.Error("the classic choice should be saved")
	}
	press("V") // a panel key does nothing on the list
	if h.apolloFull {
		t.Error("panel keys should not act on the classic list")
	}
	press("`")
	if !h.apollo {
		t.Error("backtick again should come back to the panels")
	}
}

// A click selects the lamp or row under it; the wheel steps the selection.
// Every slot a console draws on screen has a click target inside the frame.
func TestApolloMouse(t *testing.T) {
	for view := 0; view < apViewCount; view++ {
		h := apolloFleet()
		h.width, h.height, h.apolloView, h.cursor = 110, 40, view, 0
		h.renderApollo()
		if len(h.apolloHits) == 0 {
			t.Fatalf("%s: no click targets", apViewNames[view])
		}
		for _, hit := range h.apolloHits {
			if hit.x < 0 || hit.y < 0 || hit.x+hit.w > h.width || hit.y+hit.h > h.height {
				t.Errorf("%s: target for item %d is off screen: %+v", apViewNames[view], hit.idx, hit)
			}
			h.cursor = 0
			if hit.idx == 0 {
				continue
			}
			h.apolloClick(tea.MouseMsg{X: hit.x + hit.w/2, Y: hit.y + hit.h/2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if h.cursor != hit.idx {
				t.Errorf("%s: a click on item %d selected %d", apViewNames[view], hit.idx, h.cursor)
			}
		}
		h.cursor = h.apolloHits[0].idx
		h.apolloClick(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
		if h.cursor == h.apolloHits[0].idx {
			t.Errorf("%s: the wheel did not move the selection", apViewNames[view])
		}
	}
}

// Every control in the header and the DSKY is a button where it is drawn,
// and a click does what its key does.
func TestApolloButtons(t *testing.T) {
	for _, size := range [][2]int{{140, 44}, {110, 26}, {80, 24}} {
		h := apolloFleet()
		h.width, h.height = size[0], size[1]
		find := func(name string) apButton {
			t.Helper()
			h.renderApollo()
			for _, b := range h.apolloButtons {
				if b.name == name {
					return b
				}
			}
			t.Fatalf("%dx%d: no %q button", size[0], size[1], name)
			return apButton{}
		}
		click := func(name string) {
			t.Helper()
			b := find(name)
			if b.x < 0 || b.y < 0 || b.x+b.w > h.width || b.y+b.h > h.height {
				t.Fatalf("%dx%d: %q is off screen: %+v", size[0], size[1], name, b)
			}
			h.apolloClick(tea.MouseMsg{X: b.x + b.w/2, Y: b.y + b.h/2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		}
		at := func(b apButton) string { // what is drawn where the button is, now
			lines := strings.Split(ansi.Strip(h.renderApollo()), "\n")
			r := []rune(lines[b.y])
			if b.x+b.w > len(r) {
				return ""
			}
			return string(r[b.x : b.x+b.w])
		}

		// The console names switch consoles.
		click("console:TRACK")
		if h.apolloView != apViewTrack {
			t.Errorf("%dx%d: clicking TRACK left the view on %s", size[0], size[1], apViewNames[h.apolloView])
		}
		if s := at(find("console:TRACK")); !strings.Contains(s, "TRACK") && strings.TrimSpace(s) != "T" {
			t.Errorf("%dx%d: the TRACK button is not over the word TRACK: %q", size[0], size[1], s)
		}
		click("console:MISSION")

		// A counter filters to its state; again (or PROG) shows everything.
		click("seg:err")
		if h.statusFilter != session.StatusError {
			t.Errorf("%dx%d: ERROR should filter to errors", size[0], size[1])
		}
		click("seg:clear")
		if h.statusFilter != "" {
			t.Errorf("%dx%d: cleared again", size[0], size[1])
		}
		if h.apolloHeadLen != 1 {
			t.Errorf("%dx%d: the top bar should be one line, got %d", size[0], size[1], h.apolloHeadLen)
		}

		// The DSKY's buttons press their keys.
		was := h.sortMode
		click("sort")
		if h.sortMode == was {
			t.Errorf("%dx%d: SORT did not change the sort", size[0], size[1])
		}
		if s := at(find("sort")); !strings.Contains(s, "SORT") {
			t.Errorf("%dx%d: the SORT button is not over its chip: %q", size[0], size[1], s)
		}
		if size[0] >= 110 {
			click("legend")
			if !h.apolloLegend {
				t.Errorf("%dx%d: LEGEND did not open the legend", size[0], size[1])
			}
			for i, l := range strings.Split(h.renderApollo(), "\n") {
				if lipgloss.Width(l) > h.width {
					t.Errorf("%dx%d: with the legend, line %d is too wide", size[0], size[1], i)
				}
			}
		}
	}
}

// On the one-column console (TRACK) up and down walk the rows and
// right and left jump to the next and previous group.
func TestApolloLeftRightJumpGroups(t *testing.T) {
	h := apolloFleet()
	h.width, h.height, h.apolloView = 120, 50, apViewTrack
	slots := h.apolloBody(time.Now()).slots
	blockOf := map[int]int{}
	for _, s := range slots {
		blockOf[s.idx] = s.block
	}
	h.cursor = slots[1].idx // the first session of the first group
	h.apolloKey(tea.KeyMsg{Type: tea.KeyRight})
	if blockOf[h.cursor] != 1 {
		t.Fatalf("right should land in the second group, got block %d", blockOf[h.cursor])
	}
	if h.cursor != slots[func() int {
		for i, s := range slots {
			if s.block == 1 {
				return i
			}
		}
		return -1
	}()].idx {
		t.Error("right should land on the next group's first row")
	}
	h.apolloKey(tea.KeyMsg{Type: tea.KeyLeft})
	if blockOf[h.cursor] != 0 || h.cursor != slots[0].idx {
		t.Errorf("left should go back to the first group's first row, got item %d", h.cursor)
	}
	h.apolloKey(tea.KeyMsg{Type: tea.KeyDown})
	if h.cursor != slots[1].idx {
		t.Errorf("down should step one row, got item %d", h.cursor)
	}
}

// In a window too short for the console, every row can be scrolled to: the
// selected row is drawn whole, never under a "more" marker or the DSKY.
func TestApolloScrollReachesEveryRow(t *testing.T) {
	for _, view := range []int{apViewTrack, apViewMission} {
		for _, height := range []int{20, 24, 30} {
			h := apolloFleet()
			h.width, h.height, h.apolloView = 120, height, view
			for _, s := range h.apolloBody(time.Now()).slots {
				it := h.flatItems[s.idx]
				if it.Session == nil {
					continue
				}
				h.cursor = s.idx
				lines := strings.Split(ansi.Strip(h.renderApollo()), "\n")
				// Only the console's own lines count: the DSKY names the
				// selection too, which would hide the bug this guards.
				out := strings.Join(lines[h.apolloHeadLen:h.height-len(h.apolloFoot())], "\n")
				want := strings.ToUpper(it.Session.Title)
				if view == apViewMission { // a lamp wraps its name: look for the first word
					want = strings.Fields(want)[0]
				}
				if !strings.Contains(strings.ToUpper(out), want) {
					t.Errorf("%s %d high: the selected %q is not on screen", apViewNames[view], height, it.Session.Title)
				}
			}
		}
	}
}

// Compact MISSION: lit and unread sessions are four-row lamps, the rest are
// one-line [NAME AGE] tags; V shows every lamp full, and it takes more lines.
func TestApolloCompactTags(t *testing.T) {
	h := apolloFleet()
	h.width, h.height, h.apolloView = 140, 80, apViewMission
	compact := h.apolloBody(time.Now())
	out := ansi.Strip(strings.Join(compact.lines, "\n"))
	if !strings.Contains(out, "● INVOICE") || !strings.Contains(out, "● SITE") {
		t.Errorf("idle sessions should be tags:\n%s", out)
	}
	if strings.Contains(out, "● API SERVER") || !strings.Contains(out, "API SERVER") {
		t.Error("a running session keeps its lamp")
	}
	for _, s := range compact.slots {
		it := h.flatItems[s.idx]
		if it.Session != nil && apCompactable(it.Session) && (s.h != 1 || s.w != apTileW) {
			t.Errorf("%s: a button is one line, a lamp wide; got %dx%d", it.Session.Title, s.w, s.h)
		}
	}
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	full := h.apolloBody(time.Now())
	if strings.Contains(ansi.Strip(strings.Join(full.lines, "\n")), "● SITE") {
		t.Error("V should show every lamp full, no tags")
	}
}

// f folds a lamp to a button and opens a button to a lamp; a folded lamp
// opens by itself when the session next needs you.
func TestApolloFold(t *testing.T) {
	h := apolloFleet()
	h.width, h.height, h.apolloView = 140, 80, apViewMission
	var waiting, idle *session.Instance
	for _, s := range h.instances {
		if s.GetStatusThreadSafe() == session.StatusWaiting && s.Flag == session.FlagNone && waiting == nil {
			waiting = s
		}
		if s.GetStatusThreadSafe() == session.StatusIdle && s.Flag == session.FlagNone && idle == nil {
			idle = s
		}
	}
	at := func(inst *session.Instance) {
		for i, it := range h.flatItems {
			if it.Session == inst {
				h.cursor = i
			}
		}
	}
	at(waiting)
	if h.apolloAsButton(waiting) {
		t.Fatal("a waiting session starts as a lamp")
	}
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if !h.apolloAsButton(waiting) {
		t.Fatal("f should fold it to a button")
	}
	// It needs you again: waiting since after the fold.
	waiting.CreatedAt = time.Now().Add(time.Second)
	if h.apolloAsButton(waiting) {
		t.Error("a folded lamp should open when it next needs you")
	}
	// Open is sticky: once a lamp, it stays one after it goes quiet.
	if h.apolloAsButton(waiting) {
		t.Fatal("reopened")
	}
	waiting.Status = session.StatusIdle
	if h.apolloAsButton(waiting) {
		t.Error("a lamp must not collapse by itself when the session goes quiet")
	}
	at(idle)
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if h.apolloAsButton(idle) {
		t.Error("f on a button should open it as a lamp")
	}
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if !h.apolloAsButton(idle) {
		t.Error("f again should fold it back")
	}
}

// The open and folded lamps are remembered: saved with the console's
// settings and put back, dropping sessions that no longer exist.
func TestApolloLampsRemembered(t *testing.T) {
	h := apolloFleet()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	h.apolloOpened = map[string]bool{"c": true, "gone": true}
	h.apolloFolded = map[string]time.Time{"a": at}
	opened, folded := h.apolloLampsSaved()
	if strings.Join(opened, ",") != "c" || folded["a"] == "" || len(folded) != 1 {
		t.Fatalf("saved %v %v; want c open, a folded, the gone session dropped", opened, folded)
	}
	g := apolloFleet()
	g.apolloLampsRestore(opened, folded)
	if !g.apolloOpened["c"] || !g.apolloFolded["a"].Equal(at) {
		t.Errorf("restored %v %v", g.apolloOpened, g.apolloFolded)
	}
	var c *session.Instance
	for _, s := range g.instances {
		if s.ID == "c" {
			c = s
		}
	}
	if g.apolloAsButton(c) {
		t.Error("a lamp open before the restart should still be open")
	}
}

// The top bar is one line: the consoles, and only errors or a filter in
// force.
func TestApolloTopBar(t *testing.T) {
	for _, w := range []int{200, 140, 100, 80, 60} {
		h := apolloFleet()
		h.width, h.height = w, 40
		out := strings.Split(h.renderApollo(), "\n")
		if h.apolloHeadLen != 1 || lipgloss.Width(out[0]) > w {
			t.Errorf("width %d: the top bar should be one line within the width (%d lines, %d wide)", w, h.apolloHeadLen, lipgloss.Width(out[0]))
		}
		bar := ansi.Strip(out[0])
		for _, gone := range []string{"WAITING", "RUNNING", "TODAY", "NEXT"} {
			if strings.Contains(bar, gone) {
				t.Errorf("width %d: %s is not on the bar any more: %q", w, gone, bar)
			}
		}
		if w >= 80 && !strings.Contains(bar, "ERROR") {
			t.Errorf("width %d: the bar should show the error: %q", w, bar)
		}
	}
}

// Shift+Left/Right inside a session walks the open lamps only: a lamp
// folded with f, or a quiet one-line button, is skipped.
func TestApolloRingIsTheOpenLamps(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 40
	h.renderApollo()
	byID := map[string]*session.Instance{}
	for _, s := range h.instances {
		byID[s.ID] = s
	}
	// a and b are lit (running, waiting); c is marked unread, so a lamp too;
	// f, h, i are quiet buttons. Fold b.
	h.cursor = -1
	for i, it := range h.flatItems {
		if it.Session == byID["b"] {
			h.cursor = i
		}
	}
	h.apolloFoldToggle()
	walk := func(from string) string {
		n := neighbourInRing(h.flatItems, byID[from], true, h.inWorkingSet)
		if n == nil {
			return ""
		}
		return n.ID
	}
	seen := map[string]bool{}
	at := "a"
	for i := 0; i < len(h.instances); i++ {
		seen[at] = true
		at = walk(at)
	}
	for _, id := range []string{"b", "f", "h", "i"} {
		if seen[id] {
			t.Errorf("the ring visited %s, which is folded or a quiet button", id)
		}
	}
	for _, id := range []string{"a", "c", "d", "g"} {
		if !seen[id] {
			t.Errorf("the ring skipped %s, an open lamp", id)
		}
	}
}

// The selected lamp's outline is heavy white dashes that march: each tick
// the dashes shift, and the outline never goes away.
func TestApolloSelectionMarches(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 40
	h.apolloExpanded = map[string]bool{"a": true} // the outline is on a full-size lamp
	for i, it := range h.flatItems {
		if it.Session != nil && it.Session.ID == "a" {
			h.cursor = i
		}
	}
	a := ansi.Strip(h.renderApollo())
	if !strings.Contains(a, "┏━╍━╍") {
		t.Fatalf("the selected lamp should have a marching outline")
	}
	h.Update(apolloBlinkMsg{})
	b := ansi.Strip(h.renderApollo())
	if !strings.Contains(b, "┏╍━╍━") {
		t.Error("after a tick the dashes should have stepped, still outlined")
	}
}

// A closed group leaves the panels for the strip at the bottom; selecting
// it there and pressing Enter brings it back as a panel.
func TestApolloStripHoldsClosedGroups(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 50
	h.groupTree.ToggleGroup("backend")
	h.rebuildFlatItems()
	out := ansi.Strip(h.renderApollo())
	if strings.Contains(out, "╭─ BACKEND") {
		t.Fatal("a closed group should not take a panel")
	}
	if !strings.Contains(out, "▸ BACKEND 3") {
		t.Fatalf("the strip should hold the closed group with its count:\n%s", out)
	}
	var head int = -1
	for _, s := range h.apolloBody(time.Now()).slots {
		if it := h.flatItems[s.idx]; it.Type == session.ItemTypeGroup && it.Path == "backend" {
			head = s.idx
		}
	}
	if head < 0 {
		t.Fatal("the strip button should be a slot the arrows and mouse reach")
	}
	h.cursor = head
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyEnter})
	if out := ansi.Strip(h.renderApollo()); strings.Contains(out, "▸ BACKEND") || !strings.Contains(out, "BACKEND  (1)") {
		t.Error("Enter on the strip button should open the group as a panel")
	}
}

// The strip is its own row: left and right walk along it and stop at the
// ends; a panel's left and right never land in it; up leaves it; a single
// click on a strip button opens it. The bays sit in it too.
func TestApolloStripNavigation(t *testing.T) {
	for _, w := range []int{80, 160, 200} {
		h := apolloFleet()
		h.width, h.height = w, 60
		h.groupTree.ToggleGroup("backend")
		h.groupTree.ToggleGroup("web")
		h.rebuildFlatItems()
		h.renderApollo()
		var strip []apSlot
		for _, s := range h.apolloBody(time.Now()).slots {
			if s.strip {
				strip = append(strip, s)
			}
		}
		if len(strip) < 3 {
			t.Fatalf("width %d: want the two closed groups and a bay in the strip, got %d", w, len(strip))
		}
		hasBay := false
		for _, s := range strip {
			if h.flatItems[s.idx].Type == session.ItemTypeSnoozeFold {
				hasBay = true
			}
		}
		if !hasBay {
			t.Errorf("width %d: a closed bay should sit in the strip", w)
		}
		key := func(k tea.KeyType) { h.apolloKey(tea.KeyMsg{Type: k}) }
		h.cursor = strip[0].idx
		key(tea.KeyLeft)
		if h.cursor != strip[0].idx {
			t.Errorf("width %d: left at the strip's start should stay put", w)
		}
		key(tea.KeyRight)
		if h.cursor != strip[1].idx {
			t.Errorf("width %d: right should go to the next strip button", w)
		}
		h.cursor = strip[len(strip)-1].idx
		key(tea.KeyRight)
		if h.cursor != strip[len(strip)-1].idx {
			t.Errorf("width %d: right at the strip's end should stay put", w)
		}
		h.cursor = strip[0].idx // the strip's first line: up leaves it
		key(tea.KeyUp)
		for _, s := range strip {
			if s.idx == h.cursor {
				t.Errorf("width %d: up should leave the strip for a panel", w)
			}
		}
		// From every panel slot, left and right never land in the strip.
		inStrip := map[int]bool{}
		for _, s := range strip {
			inStrip[s.idx] = true
		}
		for _, s := range h.apolloBody(time.Now()).slots {
			if s.strip {
				continue
			}
			for _, k := range []tea.KeyType{tea.KeyLeft, tea.KeyRight} {
				h.cursor = s.idx
				key(k)
				if inStrip[h.cursor] {
					t.Errorf("width %d: %v from a panel landed in the strip", w, k)
				}
			}
		}
		// One click on a strip button opens it.
		h.cursor = 0
		h.renderApollo()
		var hit *apSlot
		for i := range h.apolloHits {
			if h.apolloHits[i].strip && h.flatItems[h.apolloHits[i].idx].Path == "backend" {
				hit = &h.apolloHits[i]
			}
		}
		if hit == nil {
			t.Fatalf("width %d: the BACKEND strip button is not clickable", w)
		}
		h.apolloClick(tea.MouseMsg{X: hit.x + 1, Y: hit.y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if !h.groupTree.Groups["backend"].Expanded {
			t.Errorf("width %d: one click should open the group", w)
		}
	}
}

// Leaving a session you have read marks it "come back" (green outline); one
// whose agent is still working keeps its lamp. A come-back session that
// runs or finishes again shows lit, the mark underneath.
func TestApolloLeftSessionComesBack(t *testing.T) {
	h := apolloFleet()
	byID := map[string]*session.Instance{}
	for _, s := range h.instances {
		byID[s.ID] = s
	}
	read, busy := byID["d"], byID["a"] // waiting, running
	h.Update(leftSessionMsg{inst: read, next: statusUpdateMsg{}})
	if read.Flag != session.FlagUnread {
		t.Errorf("a session read and left should be marked come back, got %v", read.Flag)
	}
	h.Update(leftSessionMsg{inst: busy, next: statusUpdateMsg{}})
	if busy.Flag != session.FlagNone {
		t.Errorf("a session still running should keep no mark, got %v", busy.Flag)
	}
	read.Status = session.StatusIdle // what the status check makes of a seen, finished session
	if w, _, lit := apolloLamp(read); w != "UNREAD" || lit {
		t.Errorf("read and left, idle: want the UNREAD outline, got %s lit=%v", w, lit)
	}
	read.Status = session.StatusRunning
	if w, _, lit := apolloLamp(read); w != "RUN" || !lit {
		t.Errorf("a reply runs it: want RUN lit through the mark, got %s", w)
	}
	read.Status = session.StatusWaiting
	if w, c, lit := apolloLamp(read); w != "WAIT" || c != apGreen || !lit {
		t.Errorf("finished again: want bright green WAIT, got %s", w)
	}
	parked := byID["h"]
	parked.Flag, parked.Status = session.FlagParkedBlue, session.StatusWaiting
	if w, _, _ := apolloLamp(parked); w != "HOLD" {
		t.Errorf("a hold mark still shows over a waiting agent, got %s", w)
	}
}

// u cycles come back → parked → hold → idle → bright green → come back.
func TestApolloMarkCycle(t *testing.T) {
	h := apolloFleet()
	var inst *session.Instance
	for _, s := range h.instances {
		if s.ID == "f" { // idle, no mark
			inst = s
		}
	}
	inst.Acknowledge()
	type step struct {
		flag  session.SessionFlag
		acked bool
	}
	want := []step{
		{session.FlagNone, false},      // idle → bright green
		{session.FlagUnread, true},     // → come back
		{session.FlagParkedRed, true},  // → parked
		{session.FlagParkedBlue, true}, // → hold
		{session.FlagNone, true},       // → idle, stays idle
		{session.FlagNone, false},      // → bright green again
	}
	for i, w := range want {
		h.cycleMark(inst)
		if inst.Flag != w.flag || inst.IsAcknowledged() != w.acked {
			t.Errorf("press %d: flag %v acked %v, want %v %v", i+1, inst.Flag, inst.IsAcknowledged(), w.flag, w.acked)
		}
	}
}

// On the panels the waiting ring skips a closed group: its sessions are not
// in the list it walks; the classic list still walks them.
func TestApolloWaitingRingSkipsClosedGroups(t *testing.T) {
	h := apolloFleet()
	h.groupTree.ToggleGroup("backend") // close BACKEND: d (waiting) is inside
	h.rebuildFlatItems()
	in := func(items []session.Item, id string) bool {
		for _, it := range items {
			if it.Session != nil && it.Session.ID == id {
				return true
			}
		}
		return false
	}
	if in(h.waitingRingItems(), "d") {
		t.Error("the panels' waiting ring should skip a closed group")
	}
	if !in(h.waitingRingItems(), "b") {
		t.Error("an open group's waiting session should stay in the ring")
	}
	h.apollo = false
	if !in(h.waitingRingItems(), "d") {
		t.Error("the classic list keeps walking collapsed groups")
	}
}

// Inside a session on the panels: Shift+Left/Right cycles the open lamps of
// its own group, wrapping; Shift+Up/Down jumps to the next or previous group
// that has an open lamp, wrapping, and lands on its first.
func TestApolloShiftArrowsByGroup(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 40
	h.renderApollo()
	byID := map[string]*session.Instance{}
	for _, s := range h.instances {
		byID[s.ID] = s
	}
	live := func(i *session.Instance) bool { return h.inWorkingSet(i) }
	inGroup := func(from string) func(*session.Instance) bool {
		return func(i *session.Instance) bool { return i.GroupPath == byID[from].GroupPath && live(i) }
	}
	// Within BACKEND (d waiting, e error are open lamps): d -> e -> d.
	if n := neighbourInRing(h.flatItems, byID["d"], true, inGroup("d")); n == nil || n.ID != "e" {
		t.Errorf("right from d should be e in BACKEND, got %v", n)
	}
	if n := neighbourInRing(h.flatItems, byID["e"], true, inGroup("e")); n == nil || n.ID != "d" {
		t.Errorf("right from e should wrap to d, got %v", n)
	}
	// Between groups: from BACKEND down lands on the next group's first open lamp.
	var order []string
	for _, it := range h.flatItems {
		if it.Type == session.ItemTypeGroup {
			order = append(order, it.Path)
		}
	}
	next := neighbourGroup(h.flatItems, byID["d"], true, live)
	if next == nil || next.GroupPath == "backend" {
		t.Fatalf("down from BACKEND should leave BACKEND, got %v (groups %v)", next, order)
	}
	back := neighbourGroup(h.flatItems, next, false, live)
	if back == nil || back.GroupPath != "backend" {
		t.Errorf("up should come back to BACKEND, got %v", back)
	}
}

// When the board is taller than the screen, the selection stays near the
// middle and the board moves with it; it never sits under a "more" marker.
func TestApolloScrollKeepsSelectionCentered(t *testing.T) {
	h := apolloFleet()
	h.apolloFull = true // every lamp full size: a tall board
	h.width, h.height = 60, 20
	body := h.apolloBody(time.Now())
	head, foot := 1, len(h.apolloFoot())
	avail := h.height - head - foot
	if len(body.lines) <= avail {
		t.Skipf("board fits (%d <= %d); nothing scrolls", len(body.lines), avail)
	}
	for _, sl := range body.slots {
		h.cursor = sl.idx
		out := strings.Split(ansi.Strip(h.renderApollo()), "\n")
		b := h.apolloBody(time.Now())
		var y = -1
		for _, hit := range h.apolloHits {
			if hit.idx == h.cursor {
				y = hit.y
			}
		}
		if y < 0 {
			t.Fatalf("item %d: selection not on screen", h.cursor)
		}
		if strings.Contains(out[y], "more lines") {
			t.Errorf("item %d: selection under a more marker", h.cursor)
		}
		mid := head + avail/2
		atTop := b.selLo < avail/2
		atBottom := b.selHi > len(b.lines)-avail/2
		if !atTop && !atBottom && (y < mid-4 || y > mid+4) {
			t.Errorf("item %d: selection at line %d, want near the middle (%d)", h.cursor, y, mid)
		}
	}
}

// Lit lamps start as one line (name and age, the state as the fill, no
// state word); c expands only the selected lamp, and c again folds it back.
// The others stay one line. The choice is saved.
func TestApolloCollapse(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 40
	slim := ansi.Strip(h.renderApollo())
	if strings.Contains(slim, "WAIT ") || !strings.Contains(slim, "BILLING ENGINE") {
		t.Errorf("lit lamps start as one line, name kept, no state word:\n%s", slim)
	}
	for i, it := range h.flatItems {
		if it.Session != nil && it.Session.ID == "d" {
			h.cursor = i
		}
	}
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	for _, sl := range h.apolloBody(time.Now()).slots {
		it := h.flatItems[sl.idx]
		if it.Session == nil {
			continue
		}
		switch {
		case it.Session.ID == "d" && sl.h != apTileH:
			t.Errorf("c should expand the selected lamp, it is %d lines", sl.h)
		case it.Session.ID != "d" && sl.h != 1:
			t.Errorf("%s should stay one line, it is %d", it.Session.ID, sl.h)
		}
	}
	if st := h.uiStateNow(); len(st.ApolloExpanded) != 1 || st.ApolloExpanded[0] != "d" {
		t.Errorf("the expanded lamp should be saved, got %v", st.ApolloExpanded)
	}
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if h.apolloExpanded["d"] {
		t.Error("c again should collapse it")
	}
}

// R asks about the selected session; R again in the question asks about all.
// A queued restart waits while the agent works and starts once it is idle.
// Esc cancels a restart still waiting.
func TestApolloFreshRestartQueue(t *testing.T) {
	h := apolloFleet()
	h.width, h.height = 160, 40
	h.confirmDialog = NewConfirmDialog()
	h.resumingSessions = map[string]time.Time{}
	h.instanceByID = map[string]*session.Instance{}
	for _, inst := range h.instances {
		h.instanceByID[inst.ID] = inst
	}
	var a *session.Instance
	for i, it := range h.flatItems {
		if it.Session != nil && it.Session.ID == "a" { // running
			h.cursor, a = i, it.Session
		}
	}
	a.ClaudeSessionID = "conv-1"
	realLive := apLive
	apLive = func(*session.Instance) bool { return true }
	t.Cleanup(func() { apLive = realLive })
	press := func(k string) { h.handleConfirmDialogKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	if !h.confirmDialog.IsVisible() || h.confirmDialog.GetConfirmType() != ConfirmRestartMenu {
		t.Fatal("Shift+R should open the restart menu")
	}
	press("s")
	if h.confirmDialog.GetConfirmType() != ConfirmRestartFresh {
		t.Error("s in the menu should ask about this session")
	}
	h.handleConfirmDialogKey(tea.KeyMsg{Type: tea.KeyEsc})
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	press("t")
	if h.confirmDialog.GetConfirmType() != ConfirmRestartAll {
		t.Error("t in the menu should ask about restarting tmux")
	}
	h.handleConfirmDialogKey(tea.KeyMsg{Type: tea.KeyEsc})
	if h.confirmDialog.IsVisible() || h.freshAll {
		t.Error("Esc should cancel the question")
	}

	h.apolloQueueFresh("a")
	if cmd := h.apolloFreshTick(); cmd != nil || !h.freshQueue["a"] {
		t.Error("a running session should wait in the queue")
	}
	a.Status = session.StatusWaiting
	if cmd := h.apolloFreshTick(); cmd == nil || h.freshQueue["a"] {
		t.Error("once idle, the restart should start")
	}
	h.apolloQueueFresh("a")
	a.Status = session.StatusRunning
	h.handleMainKey(tea.KeyMsg{Type: tea.KeyEsc})
	if len(h.freshQueue) != 0 {
		t.Error("Esc should cancel a waiting restart")
	}
}

// Restart-all refuses to run from inside tmux, refuses when the server holds
// anything it could not bring back (named in the message), and otherwise
// shuts the server down once.
func TestApolloRestartAll(t *testing.T) {
	h := apolloFleet()
	killed := 0
	realKill, realList := apKillServer, apListServer
	apKillServer = func() error { killed++; return nil }
	t.Cleanup(func() { apKillServer, apListServer = realKill, realList })

	t.Setenv("TMUX", "/tmp/x,1,0")
	msg := h.restartAllCmd(nil)().(apolloRestartAllMsg)
	if killed != 0 || len(msg.errs) == 0 {
		t.Error("from inside tmux, restart-all should refuse without touching the server")
	}
	t.Setenv("TMUX", "")
	msg = h.restartAllCmd(nil)().(apolloRestartAllMsg)
	if killed != 1 || len(msg.errs) != 0 {
		t.Errorf("restart-all should shut the server down once (killed %d, errs %v)", killed, msg.errs)
	}

	apListServer = func() ([]string, error) { return []string{"my-own-tmux"}, nil }
	if p := h.apolloRestartPlan(); len(p.refuse) != 1 || !strings.Contains(p.refuse[0], "my-own-tmux") {
		t.Errorf("a tmux session Apollo does not manage should block restart-all, got %v", p.refuse)
	}
	apListServer = func() ([]string, error) { return nil, fmt.Errorf("server busy") }
	if p := h.apolloRestartPlan(); len(p.refuse) == 0 {
		t.Error("a listing that fails should block restart-all, not read as nothing unmanaged")
	}
	h.resumingSessions = map[string]time.Time{}
	h.freshAll = true
	h.apolloFreshTick()
	if h.freshAll || killed != 1 {
		t.Error("a blocked restart-all should be dropped without touching the server")
	}
}

// Resume-all reconnects every session not running that has something to
// resume; running, put-away and conversation-less ones are left alone.
func TestApolloResumeAll(t *testing.T) {
	h := apolloFleet()
	h.resumingSessions = map[string]time.Time{}
	h.instanceByID = map[string]*session.Instance{}
	for _, inst := range h.instances {
		h.instanceByID[inst.ID] = inst
		inst.ClaudeSessionID = "conv-" + inst.ID
	}
	byID := h.instanceByID
	byID["c"].ClaudeSessionID = "" // nothing to resume
	realLive := apLive
	apLive = func(i *session.Instance) bool { return i.ID == "a" } // only a is running
	t.Cleanup(func() { apLive = realLive })
	got := map[string]bool{}
	for _, inst := range h.apolloResumables() {
		got[inst.ID] = true
	}
	for _, id := range []string{"a", "c", "j", "k"} { // running, no conversation, snoozed, archived
		if got[id] {
			t.Errorf("resume-all should leave %s alone", id)
		}
	}
	if !got["b"] || !got["d"] {
		t.Errorf("resume-all should reconnect sessions not running, got %v", got)
	}
	if cmd := h.apolloResumeAll(); cmd == nil || !strings.Contains(h.apolloNotice, "reconnecting") {
		t.Error("resume-all should start the reconnects and say so")
	}
}

// A mark set with Option+M inside a session stands when you leave it; one
// not set there is replaced by "come back" as before.
func TestApolloMarkInsideSession(t *testing.T) {
	h := apolloFleet()
	var inst *session.Instance
	for _, s := range h.instances {
		if s.ID == "f" {
			inst = s
		}
	}
	inst.Acknowledge()
	h.cycleMark(inst) // idle -> bright green
	h.markedInAttach = inst.ID
	if got := apMarkName(inst); got != "No mark: bright green" {
		t.Errorf("card says %q", got)
	}
	h.Update(leftSessionMsg{inst: inst, next: statusUpdateMsg{}})
	if inst.Flag != session.FlagNone {
		t.Errorf("leaving should keep the mark set inside, got %v", inst.Flag)
	}
	inst.Status = session.StatusIdle // (no tmux in tests: the status check would say error)
	h.Update(leftSessionMsg{inst: inst, next: statusUpdateMsg{}})
	if inst.Flag != session.FlagUnread {
		t.Errorf("a later leave with no mark set inside marks come back, got %v", inst.Flag)
	}
}

// The status-line mark says the same thing as the card, in the lamp's colors.
func TestApolloMarkStatus(t *testing.T) {
	inst := &session.Instance{ID: "x"}
	for flag, want := range map[session.SessionFlag]string{
		session.FlagUnread: "come back", session.FlagParkedRed: "parked", session.FlagParkedBlue: "on hold",
	} {
		inst.Flag = flag
		if got := apMarkStatus(inst); !strings.Contains(got, want) || !strings.HasPrefix(got, "#[fg=") {
			t.Errorf("%v: %q", flag, got)
		}
	}
	inst.Flag = session.FlagNone
	if got := apMarkStatus(inst); !strings.Contains(got, "bright green") {
		t.Errorf("no mark, not seen: %q", got)
	}
	inst.Acknowledge()
	if got := apMarkStatus(inst); !strings.Contains(got, "idle") {
		t.Errorf("no mark, seen: %q", got)
	}
}

// The classic list behaves as before the panels: leaving a session marks
// nothing, u cycles none → unread → parked → hold → none, snoozed and
// archived stay two folds, ? shows the classic help, and the panels' clock
// and usage scan do not start.
func TestClassicUnchanged(t *testing.T) {
	h := apolloFleet()
	h.apollo = false
	h.rebuildFlatItems()
	var d, f *session.Instance
	for _, s := range h.instances {
		switch s.ID {
		case "d":
			d = s
		case "f":
			f = s
		}
	}
	d.Status = session.StatusIdle
	h.Update(leftSessionMsg{inst: d, next: statusUpdateMsg{}})
	if d.Flag != session.FlagNone {
		t.Errorf("the classic list marks nothing on leaving, got %v", d.Flag)
	}
	want := []session.SessionFlag{session.FlagUnread, session.FlagParkedRed, session.FlagParkedBlue, session.FlagNone}
	for i, w := range want {
		h.cycleMark(f)
		if f.Flag != w {
			t.Errorf("u press %d: %v, want %v", i+1, f.Flag, w)
		}
	}
	folds := 0
	for _, it := range h.flatItems {
		if it.Type == session.ItemTypeSnoozeFold {
			folds++
		}
	}
	if folds != 2 {
		t.Errorf("snoozed and archived should be two folds on the classic list, got %d", folds)
	}
	h.helpOverlay = NewHelpOverlay()
	h.helpOverlay.SetSize(120, 60)
	h.helpOverlay.Apollo = false
	h.helpOverlay.Show()
	if strings.Contains(h.helpOverlay.View(), "AGENT APOLLO") {
		t.Error("the classic help should be the classic one")
	}
	if cmd := h.apolloStartTimers(); cmd != nil || h.apolloTimers {
		t.Error("the panels' timers should not start on the classic list")
	}
	h.apollo = true
	if cmd := h.apolloStartTimers(); cmd == nil {
		t.Error("they should start when the panels show")
	}
}

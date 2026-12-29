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

// A snoozed session is "not now", like red parking: the attached ring passes
// over it until it wakes.
func TestRingSkipsSnoozedSessions(t *testing.T) {
	items, s := fixture()
	isLive := live()
	s["dead"].Snooze(time.Now().Add(time.Hour))

	if got := neighbourInRing(items, s["api"], true, isLive); got != s["desk"] {
		t.Errorf("next from api should skip the snoozed session, got %v", idOf(got))
	}
	s["dead"].WakeFromSnooze()
	if got := neighbourInRing(items, s["api"], true, isLive); got != s["dead"] {
		t.Errorf("a woken (unread) session is reachable again, got %v", idOf(got))
	}
}

// The tick wakes only sessions whose time has passed, flips them to unread,
// and reports whether anything changed so the caller can save once.
func TestWakeDueSnoozes(t *testing.T) {
	now := time.Now()
	early := inst("early")
	late := inst("late")
	plain := inst("plain")
	early.Snooze(now.Add(-time.Minute))
	late.Snooze(now.Add(time.Hour))
	plain.Flag = session.FlagParkedRed

	h := &Home{instances: []*session.Instance{early, late, plain}}
	if woken := h.wakeDueSnoozes(now); len(woken) != 1 || woken[0] != early {
		t.Fatalf("expected only early to wake, got %v", woken)
	}
	if early.Flag != session.FlagUnread || !early.SnoozeUntil.IsZero() {
		t.Errorf("early: flag=%v until=%v, want unread/zero", early.Flag, early.SnoozeUntil)
	}
	if late.Flag != session.FlagSnoozed || late.SnoozeUntil.IsZero() {
		t.Errorf("late: flag=%v until=%v, want still snoozed", late.Flag, late.SnoozeUntil)
	}
	if plain.Flag != session.FlagParkedRed {
		t.Errorf("plain parked-red session touched: %v", plain.Flag)
	}
	if woken := h.wakeDueSnoozes(now); len(woken) != 0 {
		t.Error("second pass with nothing due should report no change")
	}
}

// Snoozing is in place: the session keeps its group, moves into the group's
// snooze fold below the live sessions (soonest wake first), and comes back to
// its manual spot on wake. Sessions left in the legacy global Snoozed group go
// home on load. order() reads with every fold open (FlattenAll).
func TestSnoozeInPlace(t *testing.T) {
	a, b, c := inst("a"), inst("b"), inst("c")
	for i, s := range []*session.Instance{a, b, c} {
		s.GroupPath, s.Order = "Work", i
	}
	h := &Home{instances: []*session.Instance{a, b, c}}
	h.groupTree = session.NewGroupTree(h.instances)
	order := func() string {
		out := ""
		for _, it := range h.groupTree.FlattenAll() {
			if it.Type == session.ItemTypeSession {
				out += it.Session.ID
			}
		}
		return out
	}

	h.snoozeSession(a, time.Now().Add(48*time.Hour))
	h.snoozeSession(b, time.Now().Add(2*time.Hour))
	if a.GroupPath != "Work" || b.GroupPath != "Work" {
		t.Fatalf("snooze moved sessions: a=%q b=%q", a.GroupPath, b.GroupPath)
	}
	if _, ok := h.groupTree.Groups[session.SnoozedGroupPath]; ok {
		t.Error("no Snoozed group should be created")
	}
	if got := order(); got != "cba" {
		t.Errorf("order = %q, want c (live) then b, a (soonest wake first)", got)
	}
	// Sinking holds under a sort key too.
	h.groupTree.SortKey = func(i *session.Instance) int64 { return map[string]int64{"a": 3, "b": 2, "c": 1}[i.ID] }
	if got := order(); got != "cba" {
		t.Errorf("sorted order = %q, want snoozed still last", got)
	}
	h.groupTree.SortKey = nil

	// Wake: back to its manual place, unread.
	b.SnoozeUntil = time.Now().Add(-time.Second)
	for _, w := range h.wakeDueSnoozes(time.Now()) {
		h.returnFromSnooze(w)
	}
	if b.Flag != session.FlagUnread || b.GroupPath != "Work" {
		t.Errorf("after wake: flag=%v group=%q", b.Flag, b.GroupPath)
	}
	if got := order(); got != "bca" {
		t.Errorf("after wake order = %q, want bca", got)
	}

	// Legacy: a session parked in the old global group goes home, still snoozed.
	d := inst("d")
	d.GroupPath = "Work"
	h.instances = append(h.instances, d)
	h.groupTree.AddSession(d)
	d.Snooze(time.Now().Add(time.Hour))
	d.SnoozeFromGroup = "Work"
	h.groupTree.MoveSessionToGroup(d, session.SnoozedGroupPath)
	if !h.migrateLegacySnoozed() {
		t.Fatal("migration should report a change")
	}
	if d.GroupPath != "Work" || d.Flag != session.FlagSnoozed || d.SnoozeFromGroup != "" {
		t.Errorf("migrated: group=%q flag=%v from=%q", d.GroupPath, d.Flag, d.SnoozeFromGroup)
	}
	if _, ok := h.groupTree.Groups[session.SnoozedGroupPath]; ok {
		t.Error("legacy Snoozed group should be gone")
	}
	if h.migrateLegacySnoozed() {
		t.Error("second migration should be a no-op")
	}
}

// The row marker: a clock for today, a calendar beyond, and both two cells
// wide so the separator logic in renderSession keeps titles aligned.
func TestSnoozeIcon(t *testing.T) {
	now := time.Date(2026, 10, 3, 16, 0, 0, 0, time.Local)
	if got := snoozeIcon(now.Add(time.Hour), now); got != "⏰" {
		t.Errorf("today: got %q", got)
	}
	if got := snoozeIcon(now.AddDate(0, 0, 1), now); got != "📅" {
		t.Errorf("tomorrow: got %q", got)
	}
	for _, ic := range []string{"⏰", "📅"} {
		if w := lipgloss.Width(ic); w != 2 {
			t.Errorf("%q width = %d, want 2", ic, w)
		}
	}
}

// The field has focus on open and typing goes straight in; Enter takes a
// typed time that parses, falls back to the first matching suggestion when
// the text is a label fragment, stays open with an error when nothing fits,
// and ↓/↑ walk the suggestions. Esc closes without a message.
func TestSnoozeDialogPicks(t *testing.T) {
	typeKeys := func(d *SnoozeDialog, s string) *SnoozeDialog {
		for _, r := range s {
			d, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		return d
	}
	pick := func(t *testing.T, d *SnoozeDialog) (*SnoozeDialog, snoozeSetMsg) {
		t.Helper()
		d, cmd := d.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if cmd == nil {
			t.Fatalf("enter should emit a command (err=%q)", d.err)
		}
		msg, ok := cmd().(snoozeSetMsg)
		if !ok || msg.instanceID != "sid" {
			t.Fatalf("got %#v, want snoozeSetMsg for sid", cmd())
		}
		if d.IsVisible() {
			t.Error("dialog should close after a pick")
		}
		return d, msg
	}

	d := NewSnoozeDialog()
	d.SetSize(100, 40)
	d.Show("sid", "notes")
	if d.cursor != -1 || !d.input.Focused() {
		t.Fatalf("field should have focus on open: cursor=%d focused=%v", d.cursor, d.input.Focused())
	}
	if len(d.suggestions) == 0 {
		t.Fatal("no suggestions built")
	}

	// Typed time wins.
	d = typeKeys(d, "2h")
	if d.input.Value() != "2h" {
		t.Fatalf("typing should land in the field, got %q", d.input.Value())
	}
	d, msg := pick(t, d)
	if dl := msg.until.Sub(time.Now()); dl < 119*time.Minute || dl > 121*time.Minute {
		t.Errorf("2h landed %v out", dl)
	}

	if msg.pick != "typed" {
		t.Errorf("typed pick label = %q, want typed", msg.pick)
	}

	// A label fragment picks the first matching suggestion and reports it.
	d.Show("sid", "notes")
	d = typeKeys(d, "week")
	rows := d.filtered()
	if len(rows) == 0 {
		t.Fatal("expected rows matching 'week' (Later this week / This weekend / In 2 weeks)")
	}
	d, msg = pick(t, d)
	if !msg.until.Equal(rows[0].At) || msg.pick != rows[0].Label {
		t.Errorf("fragment should pick %q (%v), got %q %v", rows[0].Label, rows[0].At, msg.pick, msg.until)
	}

	// Empty field + Enter takes the first suggestion.
	d.Show("sid", "notes")
	first := d.suggestions[0]
	d, msg = pick(t, d)
	// By label: the first row's time is rounded to the quarter hour and is
	// rebuilt on Enter, so a quarter mark passing mid-test would move it.
	if msg.pick != first.Label {
		t.Errorf("empty enter should pick %q, got %q at %v", first.Label, msg.pick, msg.until)
	}

	// ↓ walks the list; ↑ from the top returns to the field; typing returns too.
	d.Show("sid", "notes")
	d, _ = d.Update(tea.KeyMsg{Type: tea.KeyDown})
	d, _ = d.Update(tea.KeyMsg{Type: tea.KeyDown})
	if d.cursor != 1 || d.input.Focused() {
		t.Errorf("two downs: cursor=%d focused=%v", d.cursor, d.input.Focused())
	}
	second := d.suggestions[1]
	d, msg = pick(t, d)
	if !msg.until.Equal(second.At) {
		t.Errorf("highlighted row should win, got %v want %v", msg.until, second.At)
	}
	d.Show("sid", "notes")
	d, _ = d.Update(tea.KeyMsg{Type: tea.KeyDown})
	d, _ = d.Update(tea.KeyMsg{Type: tea.KeyUp})
	if d.cursor != -1 || !d.input.Focused() {
		t.Errorf("up from the top row should refocus the field: cursor=%d", d.cursor)
	}
	d, _ = d.Update(tea.KeyMsg{Type: tea.KeyDown})
	d = typeKeys(d, "7")
	if d.cursor != -1 || d.input.Value() != "7" {
		t.Errorf("typing on a row should return to the field: cursor=%d value=%q", d.cursor, d.input.Value())
	}

	// Nothing fits: stays open with an error.
	d.Show("sid", "notes")
	d = typeKeys(d, "soon")
	d, cmd := d.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !d.IsVisible() || d.err == "" {
		t.Errorf("unreadable entry should stay open with an error: cmd=%v visible=%v err=%q", cmd != nil, d.IsVisible(), d.err)
	}

	d.Show("sid", "notes")
	d, cmd = d.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || d.IsVisible() {
		t.Error("esc should close silently")
	}
}

// Every snoozed session, from every group, sits in one fold row at the bottom
// of the list, closed by default. Opening it lists them soonest wake first;
// left closes it. The sessions keep their own groups throughout.
func TestSnoozeFold(t *testing.T) {
	a, b, c, d, e := inst("a"), inst("b"), inst("c"), inst("d"), inst("e")
	for i, s := range []*session.Instance{a, b, c} {
		s.GroupPath, s.Order = "Work", i
	}
	d.GroupPath, e.GroupPath, e.Order = "Home", "Home", 1
	h := &Home{instances: []*session.Instance{a, b, c, d, e}}
	h.groupTree = session.NewGroupTree(h.instances)
	h.snoozeSession(a, time.Now().Add(48*time.Hour))
	h.snoozeSession(b, time.Now().Add(2*time.Hour))
	h.snoozeSession(d, time.Now().Add(24*time.Hour))

	rows := func() string {
		out := ""
		for _, it := range h.flatItems {
			switch it.Type {
			case session.ItemTypeGroup:
				out += "G"
			case session.ItemTypeSnoozeFold:
				out += fmt.Sprintf("[%d]", it.SnoozedCount)
			case session.ItemTypeSession:
				out += it.Session.ID
			}
		}
		return out
	}
	// Groups sort by name: Home (e live), Work (c live), then the one fold.
	if got := rows(); got != "GeGc[3]" {
		t.Fatalf("closed: %q, want GeGc[3]", got)
	}
	// A group header counts only the rows the group can show.
	if w, hm := h.groupTree.LiveSessionCountForGroup("Work"), h.groupTree.LiveSessionCountForGroup("Home"); w != 1 || hm != 1 {
		t.Errorf("live counts: Work %d, Home %d, want 1 and 1", w, hm)
	}
	if got := h.groupTree.SessionCountForGroup("Work"); got != 3 {
		t.Errorf("total count for Work: %d, want 3 (the CLI's count is unchanged)", got)
	}
	fold := len(h.flatItems) - 1
	if !h.flatItems[fold-1].IsLastInGroup {
		t.Error("a group's last live session draws as its last line: the fold is no longer in the group")
	}
	if got := h.flatItems[fold]; got.Level != 0 || got.Path != session.SnoozeFoldKey {
		t.Errorf("fold row: level %d path %q, want the list's left edge and the fold key", got.Level, got.Path)
	}
	if !h.flatItems[fold].SnoozeNextWake.Equal(b.SnoozeUntil) {
		t.Error("fold row should carry the soonest wake (b)")
	}

	h.cursor = fold
	h.setSnoozeFold(session.SnoozeFoldKey, true)
	if got := rows(); got != "GeGc[3]bda" {
		t.Fatalf("open: %q, want GeGc[3]bda (soonest wake first, across groups)", got)
	}
	if h.cursor != fold {
		t.Errorf("cursor %d, want the fold row %d", h.cursor, fold)
	}
	for i, want := range []string{"Work", "Home", "Work"} {
		if got := h.flatItems[fold+1+i].Path; got != want {
			t.Errorf("row %d in the fold: path %q, want its own group %q", i, got, want)
		}
	}
	if a.GroupPath != "Work" || d.GroupPath != "Home" {
		t.Error("the bucket is display only: a snoozed session keeps its group")
	}
	if !h.flatItems[len(h.flatItems)-1].IsLastInGroup {
		t.Error("the last row in the fold draws as its last line")
	}

	// A collapsed group does not hide its snoozed sessions from the bucket.
	h.groupTree.CollapseGroup("Work")
	h.rebuildFlatItems()
	if got := rows(); got != "GeG[3]bda" {
		t.Errorf("Work collapsed: %q, want GeG[3]bda", got)
	}
	h.groupTree.ExpandGroup("Work")

	h.setSnoozeFold(session.SnoozeFoldKey, false)
	if got := rows(); got != "GeGc[3]" {
		t.Errorf("closed again: %q", got)
	}

	// Waking a session sends it home and the fold shrinks; the last one out
	// removes the row.
	b.WakeFromSnooze()
	h.rebuildFlatItems()
	if got := rows(); got != "GeGbc[2]" {
		t.Errorf("b woken: %q, want GeGbc[2]", got)
	}
	a.WakeFromSnooze()
	d.WakeFromSnooze()
	h.rebuildFlatItems()
	if got := rows(); got != "GdeGabc" {
		t.Errorf("all woken: %q, want GdeGabc and no fold row", got)
	}
}

// The dense list (v1.0.32): a session row starts with its state tick in the
// group arrow's column, with no tree connector, no dot and no selection
// column; a group header starts with its arrow, with no hotkey number.
func TestDenseListRows(t *testing.T) {
	a, b, c := inst("a"), inst("b"), inst("c")
	for i, s := range []*session.Instance{a, b, c} {
		s.GroupPath, s.Order = "Work", i
		s.Title = "title-" + s.ID
	}
	d, e := inst("d"), inst("e")
	d.GroupPath, d.Order, d.Title, d.Flag = "Work", 3, "title-d", session.FlagUnread
	e.GroupPath, e.Order, e.Title, e.Flag = "Work", 4, "title-e", session.FlagParkedRed
	a.Status, b.Status, c.Status = session.StatusRunning, session.StatusIdle, session.StatusError
	h := &Home{instances: []*session.Instance{a, b, c, d, e}, listRowWidth: 34}
	h.groupTree = session.NewGroupTree(h.instances)
	h.rebuildFlatItems()

	var rows []string
	for i, it := range h.flatItems {
		var sb strings.Builder
		h.renderItem(&sb, it, i == 2, i)
		rows = append(rows, ansi.Strip(strings.TrimRight(sb.String(), "\n")))
	}
	if os.Getenv("SHOW_ROWS") != "" {
		for _, r := range rows {
			t.Logf("|%s|", r)
		}
	}
	// One column of margin, then the arrow or the mark. Bars are what the
	// agent is doing; small shapes are marks set with the u key.
	if !strings.HasPrefix(rows[0], " ▾ Work") && !strings.HasPrefix(rows[0], " ▾ work") {
		t.Errorf("header %q: want a one-column margin, then the arrow, no hotkey number", rows[0])
	}
	for i, want := range []string{" ▍ title-a", " ▏ title-b", " ✕ title-c", " • title-d", " ▪ title-e"} {
		if got := rows[i+1]; !strings.HasPrefix(got, want) {
			t.Errorf("row %d: %q, want it to start %q", i+1, got, want)
		}
	}
	for _, r := range rows {
		if strings.ContainsAny(r, "├└│●○▶") || strings.Contains(r, "1·") {
			t.Errorf("row %q still carries a connector, dot, selection arrow or hotkey", r)
		}
		if w := lipgloss.Width(r); w > 34 {
			t.Errorf("row %q is %d wide, over the list's 34", r, w)
		}
	}
}

// Archive: the snooze picker's last row puts a session away with no wake
// time. It sits in its own Archived fold under Snoozed, keeps its group,
// never wakes, and u brings it back.
func TestArchive(t *testing.T) {
	a, b, c := inst("a"), inst("b"), inst("c")
	for i, s := range []*session.Instance{a, b, c} {
		s.GroupPath, s.Order = "Work", i
	}
	h := &Home{instances: []*session.Instance{a, b, c}, apollo: true} // the panels: one collection
	h.groupTree = session.NewGroupTree(h.instances)

	rows := pickerRows(time.Now())
	if last := rows[len(rows)-1]; last.Label != session.ArchiveLabel || !last.At.IsZero() {
		t.Fatalf("the picker's last row: %+v, want Archive with no time", last)
	}

	h.snoozeSession(a, time.Time{}) // what the Archive row sends
	h.snoozeSession(b, time.Now().Add(2*time.Hour))
	if a.Flag != session.FlagArchived || !a.SnoozeUntil.IsZero() {
		t.Fatalf("a: flag %v until %v, want archived with no wake", a.Flag, a.SnoozeUntil)
	}
	if a.SnoozeDue(time.Now().AddDate(10, 0, 0)) {
		t.Error("an archived session must never come due")
	}
	if !a.Flag.IsSkipped() {
		t.Error("the Shift rings should pass over an archived session")
	}

	var keys []string
	for _, it := range h.flatItems {
		if it.Type == session.ItemTypeSnoozeFold {
			keys = append(keys, it.Path)
		}
	}
	if len(keys) != 1 || keys[0] != session.SnoozeFoldKey {
		t.Fatalf("folds: %q, want one collection for snoozed and archived", keys)
	}
	if got := h.groupTree.LiveSessionCountForGroup("Work"); got != 1 {
		t.Errorf("live count: %d, want 1 (c)", got)
	}
	if h.foldKeyFor(a) != session.SnoozeFoldKey || h.foldKeyFor(b) != session.SnoozeFoldKey {
		t.Error("archived and snoozed share the one collection")
	}

	// Open it: b (dated) first, then a (no date), each in its own group still.
	h.setSnoozeFold(session.SnoozeFoldKey, true)
	n := len(h.flatItems)
	if h.flatItems[n-2].Session != b || h.flatItems[n-1].Session != a || a.GroupPath != "Work" {
		t.Errorf("open collection: want b then a, a still in Work")
	}

	// u brings it back.
	a.Flag = a.Flag.Next()
	h.rebuildFlatItems()
	if a.Flag != session.FlagNone {
		t.Errorf("after u: %v, want no marker", a.Flag)
	}
	for _, it := range h.flatItems {
		if it.Type == session.ItemTypeSnoozeFold && it.Path == session.ArchiveFoldKey {
			t.Error("the Archived row should be gone once it is empty")
		}
	}
}

// Typed digits are a time, never a ladder row: "3" with "In 3 hours" on
// screen means 3 o'clock.
func TestSnoozeDigitsAreATime(t *testing.T) {
	d := NewSnoozeDialog()
	d.SetSize(100, 40)
	d.Show("sid", "notes")
	for _, r := range "3pm" {
		d, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	at, label, err := d.resolve(time.Now())
	if err != nil || label != "typed" || at.Hour() != 15 {
		t.Errorf("typed 3pm resolved to %v %q %v, want 3pm typed", at, label, err)
	}
	if rows := d.filtered(); len(rows) != 0 {
		t.Errorf("digits should not match a row, got %d", len(rows))
	}
}

// Digits that are not a time still find their row: "in 2 days".
func TestSnoozeDigitsThatAreNotATime(t *testing.T) {
	d := NewSnoozeDialog()
	d.SetSize(100, 40)
	d.Show("sid", "notes")
	for _, r := range "in 2 days" {
		d, _ = d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if _, label, err := d.resolve(time.Now()); err != nil || label != "In 2 days" {
		t.Errorf("\"in 2 days\" resolved to %q (%v), want the In 2 days row", label, err)
	}
}

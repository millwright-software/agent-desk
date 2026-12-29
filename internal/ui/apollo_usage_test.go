package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func usageLine(ts time.Time, id, model string, out int64) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":%q,"usage":{"input_tokens":2,"output_tokens":%d,"cache_creation_input_tokens":10,"cache_read_input_tokens":100}}}`,
		ts.UTC().Format(time.RFC3339Nano), id, model, out)
}

// Counts are per local day, one per message however many records it spans,
// inside the window only, never the synthetic model; appended lines count
// on the next scan, and a half-written last line waits for its end.
func TestUsageScanner(t *testing.T) {
	root := t.TempDir()
	s := &apUsageScanner{root: root, files: map[string]*apUsageFile{}, days: map[string]*apUsageDay{}}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	if today.After(now) {
		today = now.Add(-time.Minute)
	}
	yesterday := today.AddDate(0, 0, -1)
	old := today.AddDate(0, 0, -30)

	lines := []string{
		usageLine(old, "m0", "claude-opus-5-5", 999), // outside the window
		`{"type":"user","timestamp":"` + yesterday.UTC().Format(time.RFC3339) + `","message":{"role":"user","content":"hi"}}`,
		usageLine(yesterday, "m1", "claude-opus-5-5", 100),
		usageLine(yesterday, "m1", "claude-opus-5-5", 100), // the same message's next block
		usageLine(today, "m2", "claude-fable-5-2", 50),
		usageLine(today, "m3", "<synthetic>", 7),
		`{"type":"ai-title","title":"x"}`,
	}
	dir := filepath.Join(root, "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "a.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.scan(now)
	days, at := s.snapshot()
	if at.IsZero() {
		t.Fatal("no scan time")
	}
	y, d := days[yesterday.Format("2006-01-02")], days[today.Format("2006-01-02")]
	if y.Turns != 1 || y.Out != 100 || y.OutByFam["o"] != 100 {
		t.Errorf("yesterday: %+v, want 1 turn, 100 out, all Opus", y)
	}
	if d.Turns != 1 || d.Out != 50 || d.OutByFam["f"] != 50 || d.CacheRead != 100 || d.total() != 50+2+10+100 {
		t.Errorf("today: %+v, want 1 turn, 50 out (Fable), totals 162", d)
	}
	if _, ok := days[old.Format("2006-01-02")]; ok {
		t.Error("a day outside the window was counted")
	}

	// Appended: one whole line and half of another.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	half := usageLine(today, "m5", "claude-sonnet-5-5", 5)
	fmt.Fprintln(f, usageLine(today, "m4", "claude-fable-5-2", 20))
	fmt.Fprint(f, half[:20])
	f.Close()
	s.scan(now)
	days, _ = s.snapshot()
	if got := days[today.Format("2006-01-02")]; got.Turns != 2 || got.Out != 70 {
		t.Errorf("after an append: %+v, want 2 turns, 70 out", got)
	}
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, half[20:])
	f.Close()
	s.scan(now)
	days, _ = s.snapshot()
	if got := days[today.Format("2006-01-02")]; got.Turns != 3 || got.OutByFam["s"] != 5 {
		t.Errorf("after the half line was finished: %+v, want 3 turns with 5 Sonnet out", got)
	}
	// A rescan with nothing new changes nothing.
	s.scan(now)
	days, _ = s.snapshot()
	if got := days[today.Format("2006-01-02")]; got.Turns != 3 {
		t.Errorf("a rescan counted again: %d turns", got.Turns)
	}

	// A large file read from its end: only the window is counted, whatever
	// came before it.
	big := filepath.Join(dir, "b.jsonl")
	var sb strings.Builder
	for i := 0; i < 60000; i++ {
		sb.WriteString(usageLine(old, fmt.Sprintf("old%d", i), "claude-opus-5-5", 1) + "\n")
	}
	for i := 0; i < 3; i++ {
		sb.WriteString(usageLine(today, fmt.Sprintf("new%d", i), "claude-opus-5-5", 1000) + "\n")
	}
	if err := os.WriteFile(big, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	s.scan(now)
	days, _ = s.snapshot()
	if got := days[today.Format("2006-01-02")]; got.Turns != 6 || got.OutByFam["o"] != 3000 {
		t.Errorf("a big file: %+v, want 3 more turns with 3000 Opus out", got)
	}
}

func TestTokensShort(t *testing.T) {
	for n, want := range map[int64]string{812: "812", 4100: "4.1K", 41000: "41K", 3_200_000: "3.2M", 41_000_000: "41M", 1_100_000_000: "1.1B"} {
		if got := apTokens(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

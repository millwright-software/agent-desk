package ui

// Claude usage on the console: turns and tokens per day, from this Mac's own
// Claude Code transcripts (~/.claude/projects/**/*.jsonl). Each assistant
// record carries the usage the API reported for it.
//
// What it is not: the plan's limits. The percentage Claude Code's /usage
// shows comes from Anthropic's servers and is not written anywhere on disk,
// so it is not here. These are counts of what this machine's sessions used.
//
// Reading: a transcript runs to hundreds of MB, so each file is read once
// from its end back to the start of the window, and after that only what
// was appended. The per-file offsets and the day totals live in memory for
// the run; a restart reads the window again (in the background).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// apUsageDays is how far back the counts go.
const apUsageDays = 7

// apUsageDay is one local calendar day's totals.
type apUsageDay struct {
	Turns      int
	Out        int64 // output tokens
	In         int64 // fresh input tokens
	CacheWrite int64
	CacheRead  int64
	OutByFam   map[string]int64 // output tokens by model family: f o s h, "" other
}

func (d *apUsageDay) total() int64 { return d.Out + d.In + d.CacheWrite + d.CacheRead }

// apUsageFile is how far one transcript has been read.
type apUsageFile struct {
	offset int64
	lastID string // the last message id counted: one message spans several records
}

// apUsageScanner holds the counts between scans.
type apUsageScanner struct {
	mu    sync.Mutex
	root  string
	files map[string]*apUsageFile
	days  map[string]*apUsageDay // "2006-01-02" local
	at    time.Time              // when the last scan finished
	busy  bool

	// pub is the totals as of the last finished scan. Drawing reads it and
	// never waits on mu, which a scan holds while it reads a large file.
	pubMu   sync.RWMutex
	pubDays map[string]apUsageDay
	pubAt   time.Time
}

var apUsage = &apUsageScanner{files: map[string]*apUsageFile{}, days: map[string]*apUsageDay{}}

// apUsageRecord is the part of a transcript line the counts need.
type apUsageRecord struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input      int64 `json:"input_tokens"`
			Output     int64 `json:"output_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// apFamily is a model's one-letter family, as the session rows use.
func apFamily(model string) string {
	m := strings.ToLower(model)
	for _, f := range []string{"fable", "opus", "sonnet", "haiku"} {
		if strings.Contains(m, f) {
			return f[:1]
		}
	}
	return ""
}

// add counts one line, if it is an assistant record with usage that is not
// a repeat of the message just counted. Returns the record's time (zero if
// the line had none).
func (s *apUsageScanner) add(line []byte, f *apUsageFile, cutoff time.Time) time.Time {
	if !bytes.Contains(line, []byte(`"usage"`)) || !bytes.Contains(line, []byte(`"assistant"`)) {
		var t struct {
			Timestamp time.Time `json:"timestamp"`
		}
		if bytes.Contains(line, []byte(`"timestamp"`)) {
			_ = json.Unmarshal(line, &t)
		}
		return t.Timestamp
	}
	var r apUsageRecord
	if json.Unmarshal(line, &r) != nil || r.Type != "assistant" || r.Message.Usage == nil || r.Timestamp.IsZero() {
		return r.Timestamp
	}
	if r.Timestamp.Before(cutoff) || r.Message.Model == "<synthetic>" {
		return r.Timestamp
	}
	if r.Message.ID != "" && r.Message.ID == f.lastID {
		return r.Timestamp // the same message's next content block: counted once
	}
	f.lastID = r.Message.ID
	key := r.Timestamp.Local().Format("2006-01-02")
	d := s.days[key]
	if d == nil {
		d = &apUsageDay{OutByFam: map[string]int64{}}
		s.days[key] = d
	}
	u := r.Message.Usage
	d.Turns++
	d.Out += u.Output
	d.In += u.Input
	d.CacheWrite += u.CacheWrite
	d.CacheRead += u.CacheRead
	d.OutByFam[apFamily(r.Message.Model)] += u.Output
	return r.Timestamp
}

// readBack reads a new file from its end toward its start, a chunk at a
// time, counting records until it reaches ones older than the cutoff.
func (s *apUsageScanner) readBack(path string, size int64, f *apUsageFile, cutoff time.Time) {
	fh, err := os.Open(path)
	if err != nil {
		return
	}
	defer fh.Close()
	const chunk = 4 << 20
	var lines [][]byte
	end, carry := size, []byte(nil)
	for end > 0 {
		start := max(0, end-chunk)
		buf := make([]byte, end-start)
		if _, err := fh.ReadAt(buf, start); err != nil && err != io.EOF {
			return
		}
		buf = append(buf, carry...)
		parts := bytes.Split(buf, []byte{'\n'})
		if start > 0 {
			carry, parts = parts[0], parts[1:] // a line cut by the chunk's start
		} else {
			carry = nil
		}
		older := false
		for i := len(parts) - 1; i >= 0; i-- {
			if l := bytes.TrimSpace(parts[i]); len(l) > 0 {
				lines = append(lines, l)
			}
		}
		// Look at the oldest complete line read so far: once it is before the
		// cutoff, nothing further back can count.
		for i := 0; i < len(parts); i++ {
			if l := bytes.TrimSpace(parts[i]); len(l) > 0 && bytes.Contains(l, []byte(`"timestamp"`)) {
				var t struct {
					Timestamp time.Time `json:"timestamp"`
				}
				if json.Unmarshal(l, &t) == nil && !t.Timestamp.IsZero() {
					older = t.Timestamp.Before(cutoff)
					break
				}
			}
		}
		end = start
		if older {
			break
		}
	}
	// Count oldest first, so consecutive records of one message dedupe.
	for i := len(lines) - 1; i >= 0; i-- {
		s.add(lines[i], f, cutoff)
	}
	f.offset = size
}

// readOn counts what was appended since the last read.
func (s *apUsageScanner) readOn(path string, size int64, f *apUsageFile, cutoff time.Time) {
	fh, err := os.Open(path)
	if err != nil {
		return
	}
	defer fh.Close()
	buf := make([]byte, size-f.offset)
	if _, err := fh.ReadAt(buf, f.offset); err != nil && err != io.EOF {
		return
	}
	last := bytes.LastIndexByte(buf, '\n')
	if last < 0 {
		return // no complete line yet
	}
	for _, l := range bytes.Split(buf[:last], []byte{'\n'}) {
		if l = bytes.TrimSpace(l); len(l) > 0 {
			s.add(l, f, cutoff)
		}
	}
	f.offset += int64(last + 1)
}

// scan walks the transcripts touched inside the window and counts what is
// new. Safe to call from a goroutine; a scan already running is not doubled.
func (s *apUsageScanner) scan(now time.Time) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return
	}
	s.busy = true
	if s.root == "" {
		if home, err := os.UserHomeDir(); err == nil {
			s.root = filepath.Join(home, ".claude", "projects")
		}
	}
	root := s.root
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.busy, s.at = false, time.Now()
		days, at := s.copyDays(), s.at
		s.mu.Unlock()
		s.pubMu.Lock()
		s.pubDays, s.pubAt = days, at
		s.pubMu.Unlock()
	}()

	y, m, d := now.Date()
	cutoff := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(apUsageDays - 1))
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		info, err := e.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		f := s.files[path]
		switch {
		case f == nil:
			f = &apUsageFile{}
			s.files[path] = f
			s.readBack(path, info.Size(), f, cutoff)
		case info.Size() < f.offset:
			// Rewritten, not appended: what it held was already counted.
			// Start reading after its new end rather than count twice.
			f.offset = info.Size()
		case info.Size() > f.offset:
			s.readOn(path, info.Size(), f, cutoff)
		}
		return nil
	})
	s.mu.Lock()
	for k := range s.days {
		if k < cutoff.Format("2006-01-02") {
			delete(s.days, k)
		}
	}
	s.mu.Unlock()
}

// copyDays copies the day totals; the caller holds mu.
func (s *apUsageScanner) copyDays() map[string]apUsageDay {
	out := make(map[string]apUsageDay, len(s.days))
	for k, v := range s.days {
		c := *v
		c.OutByFam = map[string]int64{}
		for f, n := range v.OutByFam {
			c.OutByFam[f] = n
		}
		out[k] = c
	}
	return out
}

// snapshot is the day totals as of the last finished scan, for drawing. It
// never waits on a scan in progress.
func (s *apUsageScanner) snapshot() (map[string]apUsageDay, time.Time) {
	s.pubMu.RLock()
	defer s.pubMu.RUnlock()
	return s.pubDays, s.pubAt
}

// apolloUsageMsg says a scan finished; the next one is scheduled from it.
type apolloUsageMsg struct{}

const apolloUsageEvery = 2 * time.Minute

// apolloUsageCmd scans in the background, now (first) or after the interval.
func apolloUsageCmd(wait time.Duration) tea.Cmd {
	return tea.Tick(wait, func(time.Time) tea.Msg {
		apUsage.scan(time.Now())
		return apolloUsageMsg{}
	})
}

// apTokens is a token count in a few characters: 812, 41K, 3.2M, 1.1B.
func apTokens(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 10_000_000:
		return fmt.Sprintf("%dM", n/1_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%dK", n/1000)
	case n >= 1000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// apolloUsageLine is the short form for the DSKY's top edge: today and the
// last seven days, in turns and output tokens. Empty until the first scan.
func (h *Home) apolloUsageLine(now time.Time) string {
	days, at := apUsage.snapshot()
	if at.IsZero() {
		return "CLAUDE · COUNTING…"
	}
	today := days[now.Format("2006-01-02")]
	var week apUsageDay
	for _, d := range days {
		week.Turns += d.Turns
		week.Out += d.Out
	}
	return fmt.Sprintf("CLAUDE TODAY %d TURNS · %s OUT   7D %d · %s (%%)", today.Turns, apTokens(today.Out), week.Turns, apTokens(week.Out))
}

// apolloUsageLines is the panel (%): a bar per day of output tokens, split
// by model family, with turns and all tokens beside it.
func (h *Home) apolloUsageLines(now time.Time, w int) []string {
	days, at := apUsage.snapshot()
	white := lipgloss.NewStyle().Foreground(apWhite)
	dim := lipgloss.NewStyle().Foreground(apLine)
	famColor := map[string]lipgloss.Color{"f": apAmber, "o": apGreen, "s": apBlue, "h": apWhite, "": apDim}
	var peak int64 = 1
	var week apUsageDay
	week.OutByFam = map[string]int64{}
	for _, d := range days {
		peak = max(peak, d.Out)
		week.Turns += d.Turns
		week.Out += d.Out
		week.In += d.In
		week.CacheWrite += d.CacheWrite
		week.CacheRead += d.CacheRead
		for f, n := range d.OutByFam {
			week.OutByFam[f] += n
		}
	}
	barW := max(10, w-4-11-34)
	var body []string
	if at.IsZero() {
		body = append(body, dim.Render("counting this Mac's Claude Code transcripts (the first pass reads a week of them)…"))
	}
	for i := apUsageDays - 1; i >= 0; i-- {
		day := now.AddDate(0, 0, -i)
		d := days[day.Format("2006-01-02")]
		label := strings.ToUpper(day.Format("Mon 1/2"))
		if i == 0 {
			label = "TODAY"
		}
		// The bar: cells per family, in a fixed order, scaled to the busiest day.
		var bar strings.Builder
		cells := 0
		fams := []string{"f", "o", "s", "h", ""}
		for _, f := range fams {
			n := int(float64(d.OutByFam[f]) / float64(peak) * float64(barW))
			if d.OutByFam[f] > 0 && n == 0 {
				n = 1
			}
			n = min(n, barW-cells)
			bar.WriteString(lipgloss.NewStyle().Foreground(famColor[f]).Render(strings.Repeat("█", n)))
			cells += n
		}
		bar.WriteString(lipgloss.NewStyle().Foreground(apWell).Render(strings.Repeat("▁", barW-cells)))
		body = append(body, white.Width(10).Render(label)+" "+bar.String()+" "+
			lipgloss.NewStyle().Foreground(apAmber).Width(7).Align(lipgloss.Right).Render(apTokens(d.Out))+
			dim.Render(" out ")+white.Width(5).Align(lipgloss.Right).Render(fmt.Sprint(d.Turns))+
			dim.Render(" turns ")+dim.Width(7).Align(lipgloss.Right).Render(apTokens(d.total())))
	}
	var famLine []string
	for _, f := range []string{"f", "o", "s", "h"} {
		if week.OutByFam[f] > 0 {
			name := map[string]string{"f": "Fable", "o": "Opus", "s": "Sonnet", "h": "Haiku"}[f]
			famLine = append(famLine, lipgloss.NewStyle().Foreground(famColor[f]).Render("█ "+name+" "+apTokens(week.OutByFam[f])))
		}
	}
	body = append(body, "",
		white.Render(fmt.Sprintf("7 days: %d turns · %s output · %s input · %s cache writes · %s cache reads",
			week.Turns, apTokens(week.Out), apTokens(week.In), apTokens(week.CacheWrite), apTokens(week.CacheRead))),
		strings.Join(famLine, "   "),
		dim.Render("Counted from this Mac's Claude Code transcripts. Your plan's limits (the % that /usage shows) live on Anthropic's servers, not on disk."))
	right := "% or click to close"
	if !at.IsZero() {
		right = "UPDATED " + strings.ToUpper(strings.TrimSpace(columnAge(at, now))) + " AGO · % CLOSES"
	}
	return apolloPanel(apTitle("CLAUDE USAGE · LAST 7 DAYS", false), right, apLine, strings.Join(body, "\n"), w)
}

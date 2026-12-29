package tmux

import "testing"

// Option+S leaves an attach for the snooze picker, in both forms a Mac
// terminal sends; inside other input it is text. Option+D passes through
// to the session.
func TestSwitchForBytesOptionKeys(t *testing.T) {
	cases := map[string]SwitchDirection{
		"∂": SwitchNone, "\x1bd": SwitchNone,
		"ß": SwitchSnooze, "\x1bs": SwitchSnooze,
		"d": SwitchNone, "x∂": SwitchNone, "∂∂": SwitchNone, "\x1bdx": SwitchNone,
	}
	for in, want := range cases {
		if got := switchForBytes([]byte(in)); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

// The session a client is on is read from tmux's own listing, by process ID.
func TestClientSessionFor(t *testing.T) {
	listing := "101\tagentdesk_a\n2020\tagentdesk_b with space\n77\tagentdesk_c\n"
	for pid, want := range map[int]string{101: "agentdesk_a", 2020: "agentdesk_b with space", 77: "agentdesk_c", 20: "", 10: ""} {
		if got := clientSessionFor(listing, pid); got != want {
			t.Errorf("pid %d: got %q, want %q", pid, got, want)
		}
	}
	if got := clientSessionFor("", 1); got != "" {
		t.Errorf("an empty listing: %q", got)
	}
}

// Option+M, in both forms, is the mark key; inside other input it is text.
func TestIsMarkKey(t *testing.T) {
	for in, want := range map[string]bool{"µ": true, "\x1bm": true, "m": false, "xµ": false, "\x1bmx": false} {
		if got := isMarkKey([]byte(in)); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

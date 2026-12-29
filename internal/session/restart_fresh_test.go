package session

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/millwright-software/agent-desk/internal/tmux"
)

// RestartFresh closes the old tmux session and brings the same conversation
// back on a new one named after the current title; it refuses a Claude
// session with no conversation id and leaves it running. Runs on the
// package's private tmux server.
func TestRestartFreshMovesToANewTmuxSession(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available")
	}
	dir := t.TempDir()
	old := tmux.NewSession("Prototype", dir)
	if err := old.Start("sleep 300"); err != nil {
		t.Fatalf("start the old session: %v", err)
	}
	oldName := old.Name
	inst := &Instance{ID: "inst-1", Title: "Launcher", Tool: "claude", ProjectPath: dir, ClaudeSessionID: "conv-123"}
	inst.tmuxSession = old
	tmux.RefreshSessionCache()

	if err := inst.RestartFresh(); err != nil {
		t.Fatalf("RestartFresh: %v", err)
	}
	t.Cleanup(func() { _ = inst.tmuxSession.Kill() })
	newName := inst.tmuxSession.Name
	if !strings.HasPrefix(newName, tmux.SessionPrefix+"Launcher_") {
		t.Errorf("the new tmux session should be named after the title, got %q", newName)
	}
	if exec.Command("tmux", "has-session", "-t", "="+oldName).Run() == nil {
		t.Errorf("the old tmux session %q should be closed", oldName)
	}
	if exec.Command("tmux", "has-session", "-t", "="+newName).Run() != nil {
		t.Errorf("the new tmux session %q should be running", newName)
	}
	// What the new session was told to run: the same conversation id. (The
	// id is not a real one, so the real claude, if the shell finds it, refuses
	// at once and opens nothing.)
	var screen []byte
	for i := 0; i < 40 && !strings.Contains(string(screen), "conv-123"); i++ {
		exec.Command("sleep", "0.1").Run()
		screen, _ = exec.Command("tmux", "capture-pane", "-p", "-t", newName).Output()
	}
	if !strings.Contains(string(screen), "claude --") || !strings.Contains(string(screen), "conv-123") ||
		!strings.Contains(string(screen), "AGENTDESK_INSTANCE_ID=inst-1") {
		t.Errorf("the new session should open the same conversation for the same instance:\n%s", screen)
	}
	if inst.ClaudeSessionID != "conv-123" {
		t.Errorf("the conversation id changed to %q", inst.ClaudeSessionID)
	}

	blank := &Instance{ID: "inst-2", Title: "Blank", Tool: "claude", ProjectPath: dir}
	keep := tmux.NewSession("Blank", dir)
	if err := keep.Start("sleep 300"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = keep.Kill() })
	blank.tmuxSession = keep
	if err := blank.RestartFresh(); err == nil {
		t.Error("a session with no conversation id should be refused")
	}
	if exec.Command("tmux", "has-session", "-t", "="+keep.Name).Run() != nil {
		t.Error("a refused session must be left running")
	}
}

// Restart-all's core on a real (private) tmux server: both sessions come back
// under their titles with the same conversations, and the server is running
// again, even though closing every session empties the server first (it then
// exits by itself and kill-server finds nothing to kill).
func TestRestartAllOnFreshServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available")
	}
	dir := t.TempDir()
	var insts []*Instance
	for _, n := range []struct{ id, title, conv string }{{"i-a", "Alpha", "conv-a"}, {"i-b", "Bravo", "conv-b"}} {
		s := tmux.NewSession("old "+n.title, dir)
		if err := s.Start("sleep 300"); err != nil {
			t.Fatal(err)
		}
		inst := &Instance{ID: n.id, Title: n.title, Tool: "claude", ProjectPath: dir, ClaudeSessionID: n.conv}
		inst.tmuxSession = s
		insts = append(insts, inst)
	}
	tmux.RefreshSessionCache()
	kill := func() error { return exec.Command("tmux", "kill-server").Run() }
	done, errs := RestartAllOnFreshServer(insts, kill)
	t.Cleanup(func() {
		for _, inst := range insts {
			_ = inst.tmuxSession.Kill()
		}
	})
	if len(done) != 2 || len(errs) != 0 {
		t.Fatalf("want both back with no errors, got %d back, errs %v", len(done), errs)
	}
	for _, inst := range insts {
		name := inst.tmuxSession.Name
		if !strings.HasPrefix(name, tmux.SessionPrefix+inst.Title+"_") {
			t.Errorf("%s: new tmux name %q should come from its title", inst.Title, name)
		}
		if exec.Command("tmux", "has-session", "-t", "="+name).Run() != nil {
			t.Errorf("%s: should be running on the fresh server", inst.Title)
		}
		var screen []byte
		for i := 0; i < 40 && !strings.Contains(string(screen), inst.ClaudeSessionID); i++ {
			exec.Command("sleep", "0.1").Run()
			screen, _ = exec.Command("tmux", "capture-pane", "-p", "-t", name).Output()
		}
		if !strings.Contains(string(screen), inst.ClaudeSessionID) {
			t.Errorf("%s: should open its own conversation %s:\n%s", inst.Title, inst.ClaudeSessionID, screen)
		}
	}
}

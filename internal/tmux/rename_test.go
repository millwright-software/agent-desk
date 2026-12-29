package tmux

import (
	"os/exec"
	"testing"
)

// Rename gives a live tmux session a name from the new title, keeping its
// unique suffix; a second call that finds the rename already done adopts it.
// Runs on the package's private test server (see TestMain).
func TestSessionRenameLive(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available")
	}
	old := SessionPrefix + "Prototype_ab12cd34"
	if err := exec.Command("tmux", "new-session", "-d", "-s", old).Run(); err != nil {
		t.Fatalf("start a test session: %v", err)
	}
	defer exec.Command("tmux", "kill-session", "-t", "="+SessionPrefix+"Launcher_ab12cd34").Run()
	s := &Session{Name: old}
	if err := s.Rename("Launcher"); err != nil {
		t.Fatal(err)
	}
	want := SessionPrefix + "Launcher_ab12cd34"
	if s.Name != want {
		t.Errorf("name %q, want %q", s.Name, want)
	}
	if exec.Command("tmux", "has-session", "-t", "="+want).Run() != nil {
		t.Error("the tmux session should exist under its new name")
	}
	if exec.Command("tmux", "has-session", "-t", "="+old).Run() == nil {
		t.Error("the old name should be gone")
	}
	stale := &Session{Name: old} // a reload brought back the old name
	if err := stale.Rename("Launcher"); err != nil || stale.Name != want {
		t.Errorf("an already-renamed session should be adopted, got %q (%v)", stale.Name, err)
	}
}

package ui

// Restarts from the panels (renamed sessions kept their first tmux name, and
// long-running tmux servers go stale). Shift+R opens a menu:
//
//	a        resume all: reconnect every session that is not running
//	t        restart tmux: once every agent is idle, the tmux server is shut
//	         down and each session comes back on a fresh one, resumed
//	s        this session: a fresh tmux session named after its title, once
//	         its agent is idle (or the plain restart, for others)
//	Esc      cancels a restart still waiting for an agent to finish
//
// Waiting is checked on the console's own clock (the blink tick). Nothing is
// cut off mid-turn: a session counts as busy while running or starting.

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/millwright-software/agent-desk/internal/session"
)

// apolloRestartAllMsg reports a restart-all run.
type apolloRestartAllMsg struct {
	done int
	ids  []string
	errs []string
}

// apBusy: the agent is working, or stopped mid-turn on a question or a
// permission prompt, so a restart waits.
var apBusy = func(inst *session.Instance) bool {
	switch inst.GetStatusThreadSafe() {
	case session.StatusRunning, session.StatusStarting:
		return true
	}
	return inst.AtPrompt()
}

// apLive: the session's tmux session is running; a test replaces it.
var apLive = func(inst *session.Instance) bool { return inst.Exists() }

// apListServer lists every tmux session on the server; a test replaces it.
// An error means the list could not be read, and restart-all refuses.
var apListServer = func() ([]string, error) {
	out, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return nil, fmt.Errorf("tmux would not list its sessions: %w", err)
	}
	return strings.Fields(string(out)), nil
}

// apRestartPlan is what restart-all would do now: the sessions it brings
// back, and the reasons it must not run (anything on the tmux server it
// could not bring back would be closed for good).
type apRestartPlan struct {
	insts   []*session.Instance
	refuse  []string
	working []string
}

// apolloRestartPlan reads the plan from the live state, each time it is
// asked: a session started while restart-all waits is counted too.
func (h *Home) apolloRestartPlan() apRestartPlan {
	var p apRestartPlan
	managed := map[string]bool{}
	h.instancesMu.RLock()
	for _, inst := range h.instances {
		t := inst.GetTmuxSession()
		if t == nil || !inst.Exists() {
			continue
		}
		managed[t.Name] = true
		switch {
		case inst.Tool != "claude":
			p.refuse = append(p.refuse, inst.Title+" (not a Claude session)")
		case inst.ClaudeSessionID == "":
			p.refuse = append(p.refuse, inst.Title+" (no conversation to resume)")
		default:
			p.insts = append(p.insts, inst)
			if apBusy(inst) {
				p.working = append(p.working, inst.Title)
			}
		}
	}
	h.instancesMu.RUnlock()
	names, err := apListServer()
	if err != nil {
		p.refuse = append(p.refuse, err.Error())
	}
	for _, name := range names {
		if !managed[name] {
			p.refuse = append(p.refuse, name+" (a tmux session Apollo does not manage)")
		}
	}
	return p
}

// apMarkName says a session's mark in words, for the Option+M card.
func apMarkName(inst *session.Instance) string {
	switch inst.Flag {
	case session.FlagUnread:
		return "Marked: come back"
	case session.FlagParkedRed:
		return "Marked: parked"
	case session.FlagParkedBlue:
		return "Marked: on hold"
	}
	if inst.IsAcknowledged() {
		return "No mark: idle"
	}
	return "No mark: bright green"
}

// apMarkStatus is the mark for the tmux status line, in the lamp's colors.
func apMarkStatus(inst *session.Instance) string {
	switch inst.Flag {
	case session.FlagUnread:
		return "#[fg=#3DFF7A]○ come back"
	case session.FlagParkedRed:
		return "#[fg=#FF4B3A]○ parked"
	case session.FlagParkedBlue:
		return "#[fg=#5AA9FF]○ on hold"
	}
	if inst.IsAcknowledged() {
		return "#[fg=#6B7C8C]○ idle"
	}
	return "#[fg=#3DFF7A,bold]● bright green"
}

// apolloResumables are the sessions resume-all reconnects: not running (no
// live tmux session), restartable, not put away (snoozed or archived), and,
// for Claude, with a conversation to resume, so none comes back blank.
func (h *Home) apolloResumables() []*session.Instance {
	h.instancesMu.RLock()
	defer h.instancesMu.RUnlock()
	var out []*session.Instance
	for _, inst := range h.instances {
		if inst.Flag.IsFolded() || apLive(inst) || !inst.CanRestart() || h.hasActiveAnimation(inst.ID) {
			continue
		}
		if inst.Tool == "claude" && inst.ClaudeSessionID == "" {
			continue
		}
		out = append(out, inst)
	}
	return out
}

// apolloResumeAll is the sweep: every session not running comes back on its
// conversation; running ones are left alone.
func (h *Home) apolloResumeAll() tea.Cmd {
	insts := h.apolloResumables()
	if len(insts) == 0 {
		h.apolloNotice, h.apolloNoticeAt = "nothing to reconnect: every session is running", time.Now()
		return nil
	}
	var cmds []tea.Cmd
	for _, inst := range insts {
		h.resumingSessions[inst.ID] = time.Now()
		cmds = append(cmds, h.restartSession(inst))
	}
	h.apolloNotice, h.apolloNoticeAt = fmt.Sprintf("reconnecting %d sessions", len(insts)), time.Now()
	return tea.Batch(cmds...)
}

// apolloQueueFresh puts one session in line for a fresh restart.
func (h *Home) apolloQueueFresh(id string) {
	if h.freshQueue == nil {
		h.freshQueue = map[string]bool{}
	}
	h.freshQueue[id] = true
	if inst := h.getInstanceByID(id); inst != nil && apBusy(inst) {
		h.apolloNotice, h.apolloNoticeAt = inst.Title+": restarts when its agent is idle (Esc cancels)", time.Now()
	}
}

// apolloQueueAll puts restart-all in line; it runs once every agent is idle.
func (h *Home) apolloQueueAll() {
	h.freshAll = true
	h.freshQueue = nil // restart-all covers them
}

// apolloCancelFresh drops whatever restart is still waiting; false if none was.
func (h *Home) apolloCancelFresh() bool {
	if len(h.freshQueue) == 0 && !h.freshAll {
		return false
	}
	h.freshQueue, h.freshAll = nil, false
	h.apolloNotice, h.apolloNoticeAt = "restart cancelled", time.Now()
	return true
}

// apolloFreshTick starts whatever restart is ready: a queued session whose
// agent is idle, or restart-all once every agent is idle.
func (h *Home) apolloFreshTick() tea.Cmd {
	var cmds []tea.Cmd
	for id := range h.freshQueue {
		inst := h.getInstanceByID(id)
		if inst == nil {
			delete(h.freshQueue, id)
			continue
		}
		if apBusy(inst) {
			continue
		}
		delete(h.freshQueue, id)
		h.resumingSessions[id] = time.Now()
		cmds = append(cmds, h.restartFreshCmd(id))
	}
	if h.freshAll {
		p := h.apolloRestartPlan()
		switch {
		case len(p.refuse) > 0:
			h.freshAll = false
			h.setError(fmt.Errorf("restart all not run: these would be closed and not come back: %s", strings.Join(p.refuse, ", ")))
		case len(p.working) > 0:
			h.apolloNotice = fmt.Sprintf("restart all: waiting on %s (Esc cancels)", strings.Join(p.working, ", "))
			h.apolloNoticeAt = time.Now()
		default:
			h.freshAll, h.restartAllRunning = false, true
			for _, inst := range p.insts {
				h.resumingSessions[inst.ID] = time.Now()
			}
			h.apolloNotice, h.apolloNoticeAt = fmt.Sprintf("restarting %d sessions on a fresh tmux server…", len(p.insts)), time.Now()
			cmds = append(cmds, h.restartAllCmd(p.insts))
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// restartFreshCmd moves one session onto a fresh tmux session, off the UI
// thread, and saves its new tmux name at once (a reload meanwhile must not
// bring back the old one); the completion handler reloads.
func (h *Home) restartFreshCmd(id string) tea.Cmd {
	return func() tea.Msg {
		h.instancesMu.RLock()
		current := h.instanceByID[id]
		h.instancesMu.RUnlock()
		if current == nil {
			return sessionRestartedMsg{sessionID: id, err: fmt.Errorf("session no longer exists")}
		}
		if err := current.RestartFresh(); err != nil {
			return sessionRestartedMsg{sessionID: id, err: err}
		}
		if h.storage != nil {
			if err := h.storage.SaveWithGroups([]*session.Instance{current}, nil); err != nil {
				return sessionRestartedMsg{sessionID: id, err: fmt.Errorf("restarted, but its new tmux name could not be saved: %w", err)}
			}
		}
		return sessionRestartedMsg{sessionID: id, persisted: h.storage != nil}
	}
}

// apKillServer shuts the tmux server down; a test replaces it.
var apKillServer = func() error { return exec.Command("tmux", "kill-server").Run() }

// restartAllCmd brings every session back on a fresh tmux server. Refused
// when Agent Apollo itself runs inside tmux (the shutdown would close it).
// Each conversation id is read while the panes are alive; each session is
// closed with Kill, which makes its agent stop (a bare kill-server can leave
// Claude running); then the server goes, and each comes back resumed. The
// new names are saved here, before the UI sees the result.
func (h *Home) restartAllCmd(insts []*session.Instance) tea.Cmd {
	return func() tea.Msg {
		if os.Getenv("TMUX") != "" {
			return apolloRestartAllMsg{errs: []string{"Agent Apollo is running inside tmux; start it from a plain terminal window to restart all"}}
		}
		done, errs := session.RestartAllOnFreshServer(insts, apKillServer)
		msg := apolloRestartAllMsg{done: len(done), errs: errs}
		for _, inst := range done {
			msg.ids = append(msg.ids, inst.ID)
		}
		if h.storage != nil && len(insts) > 0 {
			if err := h.storage.SaveWithGroups(insts, nil); err != nil {
				msg.errs = append(msg.errs, "the new tmux names could not be saved: "+err.Error())
			}
		}
		return msg
	}
}

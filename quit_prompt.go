//go:build !server

package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/state"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// quitPrompt asks what to do with running servers when the app is closed.
// Anvil owns the process lifecycle, so closing the window silently would either
// abandon running servers (whose console output stops being recorded) or kill
// them without warning. Both triggers — closing the window and the platform
// quit shortcut — end up here.
type quitPrompt struct {
	app    *application.App
	window *application.WebviewWindow

	mu        sync.Mutex
	lastAsk   time.Time
	confirmed bool // the user decided to quit
	stopping  bool // servers are being stopped before quitting
}

// attach intercepts the window close. servers are checked on every attempt, so
// the prompt disappears once nothing is running.
func (q *quitPrompt) attach() {
	if q.window == nil {
		return
	}
	q.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if q.isConfirmed() {
			return // the user already decided how to quit
		}
		servers := q.runningServers()
		if len(servers) == 0 {
			return // nothing to lose: let the window close
		}
		// Keep the window open: stopping the servers happens from the dialog,
		// and the app quits explicitly once the user has decided.
		e.Cancel()
		if q.isStopping() {
			return
		}
		q.ask(servers)
	})
}

// shouldQuit is called when the platform quits the app directly (Cmd+Q, the app
// menu). Those paths bypass the window hook, so they are routed through it to
// keep a single place that asks the question.
func (q *quitPrompt) shouldQuit() bool {
	if q.isConfirmed() {
		return true
	}
	if q.isStopping() {
		// Never quit halfway through stopping: the servers would be left
		// running with no one to finish shutting them down.
		return false
	}
	servers := q.runningServers()
	if len(servers) == 0 {
		return true
	}
	if q.window == nil || !q.window.IsVisible() {
		// No window to ask in: there is nothing sensible to do but quit.
		return true
	}
	q.window.Close()
	return false
}

func (q *quitPrompt) runningServers() []instance.Instance {
	list, err := state.Inst.List()
	if err != nil {
		return nil
	}
	out := make([]instance.Instance, 0, len(list))
	for _, in := range list {
		if state.Inst.Status(in.ID).Running {
			out = append(out, in)
		}
	}
	return out
}

func (q *quitPrompt) isConfirmed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.confirmed
}

func (q *quitPrompt) isStopping() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.stopping
}

func (q *quitPrompt) setConfirmed() {
	q.mu.Lock()
	q.confirmed = true
	q.mu.Unlock()
}

// claimAsk reports whether a prompt should be shown now. A dialog dismissed by
// the window manager fires no callback, so a short window lets a second close
// attempt ask again instead of leaving the app uncloseable.
func (q *quitPrompt) claimAsk() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if now.Sub(q.lastAsk) < 2*time.Second {
		return false
	}
	q.lastAsk = now
	return true
}

func (q *quitPrompt) ask(servers []instance.Instance) {
	if !q.claimAsk() {
		return
	}
	dialog := q.app.Dialog.Question().
		SetTitle("Servers are still running").
		SetMessage(quitMessage(servers)).
		AttachToWindow(q.window)

	stop := dialog.AddButton("Stop servers and quit")
	stop.OnClick(func() { q.stopAndQuit(servers) })

	// Leaving them is legitimate (a long-lived server the user does not want
	// restarted), so it is offered, not hidden behind a warning.
	leave := dialog.AddButton("Quit and leave them running")
	leave.OnClick(func() {
		q.setConfirmed()
		q.app.Quit()
	})

	cancel := dialog.AddButton("Cancel")
	cancel.OnClick(func() {})

	dialog.SetDefaultButton(stop)
	dialog.SetCancelButton(cancel)
	dialog.Show()
}

// stopAndQuit stops every running server in parallel, then quits. The stops
// report through the normal progress tasks, so the window shows what it is
// waiting for.
func (q *quitPrompt) stopAndQuit(servers []instance.Instance) {
	q.mu.Lock()
	if q.stopping {
		q.mu.Unlock()
		return
	}
	q.stopping = true
	q.mu.Unlock()

	go func() {
		var wg sync.WaitGroup
		for _, in := range servers {
			wg.Add(1)
			go func(id, name string) {
				defer wg.Done()
				if err := state.Inst.Stop(id); err != nil {
					log.Printf("quit: stopping %s: %v", name, err)
				}
			}(in.ID, in.Name)
		}
		wg.Wait()

		q.mu.Lock()
		q.stopping = false
		q.confirmed = true
		q.mu.Unlock()
		q.app.Quit()
	}()
}

// quitMessage names the running servers and explains both outcomes.
func quitMessage(servers []instance.Instance) string {
	names := make([]string, 0, len(servers))
	for i, in := range servers {
		if i == 3 && len(servers) > 4 {
			break
		}
		names = append(names, "“"+in.Name+"”")
	}
	list := strings.Join(names, ", ")
	if len(servers) > 4 {
		list += fmt.Sprintf(" and %d more", len(servers)-3)
	}
	if len(servers) == 1 {
		return fmt.Sprintf("%s is still running.\n\n"+
			"Stop it to shut down cleanly and save the world, or quit and leave it "+
			"running in the background, where Anvil will no longer record its console output.", list)
	}
	return fmt.Sprintf("%s are still running.\n\n"+
		"Stop them to shut down cleanly and save their worlds, or quit and leave "+
		"them running in the background, where Anvil will no longer record their console output.", list)
}

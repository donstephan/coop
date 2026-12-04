package fleet

import (
	"fmt"

	"coop/internal/hub"
)

// fakeTmux is the test double for Tmux: it records sessions and pane
// options and serves ListSessions from panes.
type fakeTmux struct {
	panes    []hub.Pane
	created  [][5]string       // {name, dir, cmd, width, height}
	sessions map[string]string // session -> active pane id
	opts     map[string]string // "pane/name" -> value
	unset    []string          // "pane/name" per UnsetPaneOption call
	next     int
	newErr   error
	setErr   error
	setErrOn string // option name setErr applies to; "" for all
	listErr  error
	optErr   error  // PaneOption fails with it when set
	optReads int    // PaneOption calls
	onNew    func() // runs after NewSession records a session
}

func (f *fakeTmux) ListSessions() ([]hub.Pane, error) { return f.panes, f.listErr }

func (f *fakeTmux) NewSession(name, dir, cmd string, width, height int) error {
	if f.newErr != nil {
		return f.newErr
	}
	f.next++
	id := fmt.Sprintf("%%%d", f.next)
	if f.sessions == nil {
		f.sessions = map[string]string{}
	}
	f.sessions[name] = id
	f.created = append(f.created, [5]string{name, dir, cmd, fmt.Sprint(width), fmt.Sprint(height)})
	f.panes = append(f.panes, hub.Pane{Session: name, ID: id, Path: dir})
	if f.onNew != nil {
		f.onNew()
	}
	return nil
}

func (f *fakeTmux) ActivePane(session string) (string, error) {
	id, ok := f.sessions[session]
	if !ok {
		return "", fmt.Errorf("no session %q", session)
	}
	return id, nil
}

func (f *fakeTmux) SetPaneOption(pane, name, value string) error {
	if f.setErr != nil && (f.setErrOn == "" || f.setErrOn == name) {
		return f.setErr
	}
	if f.opts == nil {
		f.opts = map[string]string{}
	}
	f.opts[pane+"/"+name] = value
	return nil
}

func (f *fakeTmux) UnsetPaneOption(pane, name string) error {
	f.unset = append(f.unset, pane+"/"+name)
	delete(f.opts, pane+"/"+name)
	return nil
}

func (f *fakeTmux) PaneOption(pane, name string) (string, error) {
	f.optReads++
	if f.optErr != nil {
		return "", f.optErr
	}
	return f.opts[pane+"/"+name], nil
}

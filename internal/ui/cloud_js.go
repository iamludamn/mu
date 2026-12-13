package ui

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/egoist/mygo"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webmodel"
	"github.com/iamludamn/mu/internal/webrpc"
)

type cloudSync struct {
	url, profileURL, stateFile, status, lastNotice string
	migration                                      struct{ From, Workspace string }
	request                                        chan struct{} // non-nil while connected, as in the native palette
	timelines                                      *browserTimeline
	client                                         string
	files                                          uint64
	lastEdit                                       webmodel.EditContext
}

func initialCloud(saved store.Session) cloudSync {
	s := cloudSync{url: saved.CloudURL}
	s.migration.From, s.migration.Workspace = saved.CloudPreviousURL, saved.CloudWorkspace
	return s
}

type browserTimeline struct{ revision uint64 }

func (t *browserTimeline) Revision() uint64 { return t.revision }
func (t *browserTimeline) Events(path string) ([]collab.Event, error) {
	var events []collab.Event
	err := webrpc.Call("timeline.events", webmodel.TimelineRequest{Path: path}, &events)
	return events, err
}
func (t *browserTimeline) SaveComment(path string, event collab.Event) (collab.Event, error) {
	var out collab.Event
	err := webrpc.Call("timeline.comment", webmodel.TimelineRequest{Path: path, Event: event}, &out)
	t.revision++
	return out, err
}
func (t *browserTimeline) Append(path string, event collab.Event) (collab.Event, error) {
	var out collab.Event
	err := webrpc.Call("timeline.append", webmodel.TimelineRequest{Path: path, Event: event}, &out)
	t.revision++
	return out, err
}
func (t *browserTimeline) SetReverted(path, id string, reverted bool) error {
	t.revision++
	return webrpc.Call("timeline.revert", webmodel.TimelineRequest{Path: path, ID: id, Reverted: reverted}, nil)
}
func (t *browserTimeline) Delete(path string) error {
	t.revision++
	return webrpc.Call("timeline.delete", webmodel.TimelineRequest{Path: path}, nil)
}
func (t *browserTimeline) QueueRename(path, to string) error {
	t.revision++
	return webrpc.Call("timeline.rename", webmodel.TimelineRequest{Path: path, To: to}, nil)
}

func (a *App) updateConnection(c webmodel.Connection) {
	s := &a.cloud
	if c.Notice != "" && c.Notice != s.lastNotice {
		a.notice = c.Notice
	}
	s.lastNotice = c.Notice
	s.url, s.profileURL, s.status = c.URL, c.Profile, c.Status
	s.migration.From, s.migration.Workspace = c.From, c.Workspace
	if !c.Connected {
		s.request = nil
	} else if s.request == nil {
		s.request = make(chan struct{})
	}
}

func (a *App) StartBrowserWorkspace(initial webmodel.State) {
	s := &a.cloud
	s.client, s.files = rand.Text(), initial.Files
	s.stateFile = "workspace"
	s.timelines = &browserTimeline{revision: initial.Timeline}
	a.updateConnection(initial.Cloud)
	a.refreshEvents()
	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			var state webmodel.State
			err := webrpc.Async(context.Background(), "workspace.poll", nil, &state)
			mygo.RunOnMain(func() {
				if err != nil {
					a.report(err)
					if a.wake != nil {
						a.wake()
					}
					return
				}
				before := a.cloud.status
				a.updateConnection(state.Cloud)
				if s.files != state.Files {
					s.files = state.Files
					a.Refresh()
					if a.wake != nil {
						a.wake()
					}
				}
				if s.timelines.revision != state.Timeline || before != s.status {
					s.timelines.revision = state.Timeline
					a.refreshEvents()
					if a.wake != nil {
						a.wake()
					}
				}
				a.sendEditContext(true)
			})
		}
	}()
}

func (a *App) connectCloud(url, token string) string {
	if err := a.Flush(); err != nil {
		return err.Error()
	}
	var warning string
	if err := webrpc.Call("cloud.connect", map[string]string{"url": url, "token": token}, &warning); err != nil {
		return err.Error()
	}
	if err := a.refreshConnection(); err != nil {
		return err.Error()
	}
	return warning
}
func (a *App) disconnectCloud() error {
	if err := webrpc.Call("cloud.disconnect", nil, nil); err != nil {
		return err
	}
	return a.refreshConnection()
}
func (a *App) refreshConnection() error {
	var state webmodel.State
	if err := webrpc.Call("workspace.poll", nil, &state); err != nil {
		return err
	}
	a.updateConnection(state.Cloud)
	return nil
}
func (a *App) requestCloudSync() {
	a.sendEditContext(true)
	a.report(webrpc.Call("cloud.sync", nil, nil))
}
func (a *App) setFrozenDiff(string) { a.sendEditContext(false) }
func (a *App) trackDraft()          { a.sendEditContext(false) }
func (a *App) sendEditContext(heartbeat bool) {
	s := &a.cloud
	if s.client == "" {
		return
	}
	edit := webmodel.EditContext{Client: s.client, Path: a.current, Frozen: a.diffEventID, Dirty: a.draft != nil && a.draft.DirtyFor(a.current), Seq: s.lastEdit.Seq}
	if !heartbeat && s.lastEdit == edit {
		return
	}
	edit.Seq++
	s.lastEdit = edit
	go func() { _ = webrpc.Async(context.Background(), "workspace.edit", edit, nil) }()
}

// The host records external changes against the same local collaboration database.
func (a *App) detectExternalChange(string, string) bool { return false }
func (a *App) detectExternalChanges() bool              { return false }
func (a *App) scheduleExternalSync()                    { a.requestCloudSync() }

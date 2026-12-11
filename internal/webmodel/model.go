// Package webmodel defines the shared browser/host workspace messages.
package webmodel

import (
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webrpc"
)

func init() {
	webrpc.Register("path", store.ErrPath)
	webrpc.Register("note", store.ErrNote)
	webrpc.Register("conflict", store.ErrConflict)
	webrpc.Register("event", collab.ErrEvent)
}

type State struct {
	Cloud    Connection
	Files    uint64
	Timeline uint64
}

type Connection struct {
	URL, From, Workspace, Profile, Status, Notice string
	Connected                                     bool
}

type Bootstrap struct {
	Directory string
	Session   store.Session
	State     State
	Platform  string
}

type EditContext struct {
	Client, Path, Frozen string
	Dirty                bool
	Seq                  uint64
}

type TimelineRequest struct {
	Path, To, ID string
	Reverted     bool
	Event        collab.Event
}

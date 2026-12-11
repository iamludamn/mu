//go:build !js

package ui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
)

type cloudSync struct {
	url, profileURL, stateFile, status string
	migration                          cloud.Migration
	cancel                             context.CancelFunc
	watchCancel                        context.CancelFunc
	request                            chan struct{}
	workers                            sync.WaitGroup
	timelines                          *collab.Store
	activeDraft                        atomic.Pointer[store.Draft]
	frozenDiff                         atomic.Pointer[string]
	debounceMu                         sync.Mutex
	debounceTimer                      *time.Timer
}

func (s *cloudSync) key(endpoint string) string {
	return "cloud-" + cloud.Revision(filepath.Base(s.stateFile)+"\x00"+endpoint)
}

func (a *App) StartCloud(stateFile string, profile *cloud.Config, setupFile string, save func(store.Session) error, timelines *collab.Store) {
	s := &a.cloud
	s.stateFile, s.timelines = stateFile, timelines
	if timelines != nil {
		a.files.SetChangeHooks(
			func(path, text string) { _ = timelines.SetBaseline(path, text) },
			func(path string) { _ = timelines.DeleteBaseline(path) },
		)
	} else {
		a.files.SetChangeHooks(nil, nil)
	}
	a.trackDraft()
	a.refreshEvents()
	a.initBaselines()
	a.refreshEvents()
	if setupFile != "" {
		a.ImportCloudSetup(setupFile, save)
		if s.request != nil {
			return
		}
	}
	if profile != nil {
		s.profileURL = profile.Server
		client, err := profile.Client()
		if err != nil {
			s.status = "Cloud sync · " + err.Error()
			a.notice = s.status
			return
		}
		s.profileURL = client.Endpoint
		a.runCloud(client)
		return
	}
	if s.url == "" {
		return
	}
	token, err := mygo.Secrets.Get(s.key(s.url))
	if err == nil {
		var client *cloud.Client
		client, err = cloud.NewMigratingClient(s.url, string(token), s.migration)
		if err == nil {
			a.runCloud(client)
			return
		}
	}
	s.status = "Reconnect to resume cloud sync."
	a.notice = s.status
}

func (a *App) trackDraft() {
	a.cloud.activeDraft.Store(a.draft)
}

func (a *App) setFrozenDiff(id string) {
	if id == "" {
		a.cloud.frozenDiff.Store(nil)
		return
	}
	v := id
	a.cloud.frozenDiff.Store(&v)
}

func (a *App) frozenDiffID(_ string) string {
	if p := a.cloud.frozenDiff.Load(); p != nil {
		return *p
	}
	return ""
}

// ImportCloudSetup consumes the iPad setup file only after saving the connection.
func (a *App) ImportCloudSetup(path string, save func(store.Session) error) {
	s := &a.cloud
	client, token, err := cloud.ReadSetup(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		switch {
		case s.url == "", s.url == client.Migration().From:
			err = a.saveCloudSetup(client, token, save)
		case s.url == client.Endpoint:
			saved, readErr := mygo.Secrets.Get(s.key(s.url))
			switch {
			case readErr == nil && bytes.Equal(saved, []byte(token)) && s.migration == client.Migration():
				// Resume cleanup after a restart between saving and removing.
			case s.migration.From != "" && s.migration.From == client.Migration().From:
				// The owner can correct the token or pinned ID of a pending cutover.
				err = a.saveCloudSetup(client, token, save)
			default:
				return
			}
		default:
			return // setup files may replace only their explicitly named source
		}
	}
	if err != nil {
		s.status = "Cloud setup · " + err.Error()
		a.notice = s.status
	} else if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.notice = "Cloud setup saved. Delete mu-sync.json in Files to remove the token copy."
	}
	if a.wake != nil {
		a.wake()
	}
}

func (a *App) saveCloudSetup(client *cloud.Client, token string, save func(store.Session) error) error {
	if err := a.Flush(); err != nil {
		return err
	}
	if err := mygo.Secrets.Set(a.cloud.key(client.Endpoint), []byte(token)); err != nil {
		return err
	}
	session := a.Session()
	migration := client.Migration()
	session.CloudURL = client.Endpoint
	session.CloudPreviousURL, session.CloudWorkspace = migration.From, migration.Workspace
	if err := save(session); err != nil {
		return err
	}
	a.cloud.url, a.cloud.migration = client.Endpoint, migration
	a.runCloud(client)
	return nil
}

// StopCloud is called after the native event loop exits and before closing the store.
func (a *App) StopCloud() {
	a.stopExternalSyncTimer()
	if a.cloud.watchCancel != nil {
		a.cloud.watchCancel()
	}
	if a.cloud.cancel != nil {
		a.cloud.cancel()
	}
	a.cloud.workers.Wait()
	a.files.SetChangeHooks(nil, nil)
}

func (a *App) runCloud(client *cloud.Client) {
	s := &a.cloud
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	request := make(chan struct{}, 1)
	s.cancel, s.request, s.status = cancel, request, "Syncing…"
	stateFile := s.stateFile
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		options := cloud.SyncOptions{Collaboration: s.timelines}
		if s.timelines != nil {
			options.BeforePull = func(path string) error {
				if draft := s.activeDraft.Load(); draft != nil {
					return draft.FlushPath(path)
				}
				return nil
			}
			options.IsDirty = func(path string) bool {
				if draft := s.activeDraft.Load(); draft != nil {
					return draft.DirtyFor(path)
				}
				return false
			}
			options.CoalesceWindow = collab.DefaultCoalesceWindow
			options.FrozenEventID = a.frozenDiffID
		}
		for ctx.Err() == nil {
			result, err := client.SyncWithOptions(ctx, a.files, stateFile, options)
			if ctx.Err() != nil {
				return
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				a.applyCloudResult(result, err)
			})
			select {
			case <-ctx.Done():
				return
			case <-request:
			case <-time.After(30 * time.Second):
			}
		}
	}()
}

func (a *App) applyCloudResult(result cloud.Result, err error) {
	s := &a.cloud
	s.status = result.String()
	if err != nil {
		s.status = "Cloud sync · " + err.Error()
	}
	if result.Pulled > 0 || len(result.Copies) > 0 {
		a.Refresh()
	}
	a.refreshEvents()
	if err != nil || len(result.Copies) > 0 {
		a.notice = s.status
	}
	if a.wake != nil {
		a.wake()
	}
}

func (a *App) requestCloudSync() {
	select {
	case a.cloud.request <- struct{}{}:
	default:
	}
}

func initialCloud(saved store.Session) cloudSync {
	return cloudSync{url: saved.CloudURL, migration: cloud.Migration{From: saved.CloudPreviousURL, Workspace: saved.CloudWorkspace}}
}

func (a *App) disconnectCloud() error {
	s := &a.cloud
	if err := mygo.Secrets.Delete(s.key(s.url)); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.url, s.status, s.request, s.cancel = "", "", nil, nil
	s.migration = cloud.Migration{}
	return nil
}

func (a *App) connectCloud(endpoint, token string) string {
	client, err := cloud.NewClient(endpoint, token)
	if err != nil {
		return err.Error()
	}
	if err = a.Flush(); err != nil {
		return err.Error()
	}
	err = mygo.Secrets.Set(a.cloud.key(client.Endpoint), []byte(token))
	if err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err.Error()
	}
	a.cloud.url, a.cloud.migration = client.Endpoint, cloud.Migration{}
	a.runCloud(client)
	if err != nil {
		return "Credential storage is unavailable. Enter your token again after restarting Mu."
	}
	return ""
}

func (a *App) sendEditContext(bool) {}

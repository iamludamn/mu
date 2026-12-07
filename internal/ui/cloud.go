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
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
)

var cloudIcon = glyph(`<path d="M6.5 18a4.5 4.5 0 0 1-.2-9 6 6 0 0 1 11.6 1A4 4 0 0 1 18 18Z"/>`)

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

func (a *App) frozenDiffID() string {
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

func (a *App) cloudPanel(c *ui.Context, panel ui.Element) {
	s, d := &a.cloud, &a.dialog
	panel.Label("Cloud sync").Padding(20).Gap(12)
	ui.Text(c, "Cloud sync").FontSize(18).FontWeight(650)
	if s.profileURL != "" {
		ui.Text(c, s.profileURL)
		ui.Text(c, "Configured by Mu/sync.json. Restart Mu after changing it.").FontSize(12)
		ui.Text(c, s.status).Label("Sync status").FontSize(12)
	} else if s.request != nil {
		ui.Text(c, s.url)
		ui.Text(c, s.status).Label("Sync status").FontSize(12)
	} else {
		ui.Text(c, "Connect this folder to a Mu notebook to sync its Markdown notes.")
		ui.TextInput(c.Key("cloud-url"), &d.input).Label("Server URL").Placeholder("https://notes.example.com").Autocorrect(false).Capitalize(ui.CapitalizeNone).Height(a.layout.target(36))
		ui.TextInput(c.Key("cloud-token"), &d.token).Password().Label("Bearer token").Placeholder("Bearer token").Autocorrect(false).Capitalize(ui.CapitalizeNone).Height(a.layout.target(36))
	}
	if d.message != "" {
		ui.Text(c, d.message).Role(ui.RoleAlert).FontSize(12)
	}
	ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
		if s.profileURL == "" && s.url != "" {
			ui.Button(c, "Disconnect").OnClick(func() {
				if err := mygo.Secrets.Delete(s.key(s.url)); err != nil && !errors.Is(err, errors.ErrUnsupported) {
					d.message = err.Error()
					return
				}
				if s.cancel != nil {
					s.cancel()
				}
				s.url, s.status, s.request, s.cancel = "", "", nil, nil
				s.migration = cloud.Migration{}
				d.input, d.token, d.message = "", "", ""
			})
		}
		ui.Button(c, "Close").OnClick(func() { d.token = ""; d.open = false })
		if s.request != nil {
			ui.PrimaryButton(c, "Sync now").OnClick(func() {
				if err := a.Flush(); err != nil {
					d.message = err.Error()
					return
				}
				a.requestCloudSync()
				s.status = "Syncing…"
			})
		} else if s.profileURL == "" {
			ui.PrimaryButton(c, "Connect").Disabled(d.input == "" || d.token == "").OnClick(func() {
				client, err := cloud.NewClient(d.input, d.token)
				if err != nil {
					d.message = err.Error()
					return
				}
				if err := a.Flush(); err != nil {
					d.message = err.Error()
					return
				}
				err = mygo.Secrets.Set(s.key(client.Endpoint), []byte(d.token))
				if err != nil && !errors.Is(err, errors.ErrUnsupported) {
					d.message = err.Error()
					return
				}
				d.message = ""
				if err != nil {
					d.message = "Credential storage is unavailable. Enter your token again after restarting Mu."
				}
				s.url, d.token = client.Endpoint, ""
				s.migration = cloud.Migration{}
				a.runCloud(client)
			})
		}
	})
}

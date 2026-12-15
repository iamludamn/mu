//go:build !js

package webworkspace

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webmodel"
)

type credentials interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
	Delete(string) error
}

type Workspace struct {
	Files     *store.Store
	Timelines *collab.Store

	settings             store.SessionFile
	stateFile, setupFile string
	secrets              credentials
	ctx                  context.Context
	stop                 context.CancelFunc
	workers              sync.WaitGroup
	request, edits       chan struct{}
	manual               chan chan error

	// configMu serializes endpoint changes across tabs and Files imports.
	configMu   sync.Mutex
	mu         sync.Mutex
	session    store.Session
	state      webmodel.State
	client     *cloud.Client
	cancelSync context.CancelFunc
	leases     map[string]editLease
	deferred   bool

	watchMu             sync.Mutex
	observed, inspected map[string]store.NoteStamp
}

func OpenWorkspace(dir string, useProfileFolder bool) (*Workspace, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	setup := ""
	if runtime.GOOS == "ios" {
		setup = filepath.Join(filepath.Dir(dir), "mu-sync.json")
	}
	return openWorkspace(dir, useProfileFolder, filepath.Join(config, "Mu"), setup, mygo.Secrets)
}

func openWorkspace(dir string, useProfileFolder bool, configDir, setupFile string, secrets credentials) (*Workspace, error) {
	var profile *cloud.Config
	if setupFile == "" {
		var err error
		profile, err = cloud.LoadConfig(configDir)
		if err != nil {
			log.Printf("Could not read cloud sync configuration: %v", err)
		}
	}
	if profile != nil && useProfileFolder {
		dir = profile.Directory
	}
	files, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	w := &Workspace{
		Files: files, setupFile: setupFile, secrets: secrets, leases: make(map[string]editLease),
		request: make(chan struct{}, 1), edits: make(chan struct{}, 1), manual: make(chan chan error),
	}
	w.ctx, w.stop = context.WithCancel(context.Background())
	ready := false
	defer func() {
		if !ready {
			w.Close()
		}
	}()
	if !profile.Matches(files.Dir()) {
		profile = nil
	}
	seed := profile == nil
	if setupFile != "" {
		_, err := os.Lstat(setupFile)
		seed = errors.Is(err, os.ErrNotExist)
	}
	w.settings, err = files.Prepare(configDir, seed)
	if err != nil {
		return nil, err
	}
	w.session, err = w.settings.Load()
	if err != nil {
		log.Printf("Could not read workspace settings: %v", err)
	}
	w.stateFile, err = files.SyncStatePath(configDir)
	if err != nil {
		return nil, err
	}
	timelineFile, err := files.CollabStatePath(configDir)
	if err != nil {
		return nil, err
	}
	w.Timelines, err = collab.Open(timelineFile)
	if err != nil {
		return nil, err
	}
	files.SetChangeHooks(
		func(path, text string) {
			if err := w.Timelines.SetBaseline(path, text); err != nil {
				log.Print(err)
			}
		},
		func(path string) {
			if err := w.Timelines.DeleteBaseline(path); err != nil {
				log.Print(err)
			}
		},
	)
	if _, err := w.refreshFiles(); err != nil {
		return nil, err
	}

	w.state.Cloud = webmodel.Connection{URL: w.session.CloudURL, From: w.session.CloudPreviousURL, Workspace: w.session.CloudWorkspace}
	w.ImportSetup()
	if w.client == nil {
		w.restore(profile)
	}
	w.workers.Add(2)
	go w.watchFiles()
	go w.syncWorker()
	ready = true
	return w, nil
}

func (w *Workspace) restore(profile *cloud.Config) {
	if profile != nil {
		w.state.Cloud.Profile = profile.Server
		c, err := profile.Client()
		if err != nil {
			w.state.Cloud.Status = "Cloud sync · " + err.Error()
			w.state.Cloud.Notice = w.state.Cloud.Status
			return
		}
		w.state.Cloud.Profile = c.Endpoint
		w.startClient(c)
	} else if endpoint := w.session.CloudURL; endpoint != "" {
		token, err := w.secrets.Get(w.key(endpoint))
		if err == nil {
			c, err := cloud.NewMigratingClient(endpoint, string(token), cloud.Migration{From: w.session.CloudPreviousURL, Workspace: w.session.CloudWorkspace})
			if err == nil {
				w.startClient(c)
				return
			}
		}
		w.state.Cloud.Status = "Reconnect to resume cloud sync."
		w.state.Cloud.Notice = w.state.Cloud.Status
	}
}

func (w *Workspace) key(url string) string {
	return "cloud-" + cloud.Revision(filepath.Base(w.stateFile)+"\x00"+url)
}

func (w *Workspace) Close() {
	w.stop()
	w.workers.Wait()
	w.Files.SetChangeHooks(nil, nil)
	if w.Timelines != nil {
		w.Timelines.Close()
	}
	w.Files.Close()
}

func (w *Workspace) Bootstrap() webmodel.Bootstrap {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.state
	s.Timeline = w.Timelines.Revision()
	return webmodel.Bootstrap{Directory: w.Files.Dir(), Platform: runtime.GOOS, Session: w.session, State: s}
}

func (w *Workspace) State() webmodel.State {
	return w.Bootstrap().State
}

func (w *Workspace) FilesChanged() {
	w.mu.Lock()
	w.state.Files++
	w.mu.Unlock()
}

func (w *Workspace) Save(session store.Session) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Connection details belong to the native host: an older tab's settings
	// must not revive a disconnected or migrated endpoint.
	session.CloudURL, session.CloudPreviousURL, session.CloudWorkspace = w.session.CloudURL, w.session.CloudPreviousURL, w.session.CloudWorkspace
	return w.saveLocked(session)
}

func (w *Workspace) saveLocked(session store.Session) error {
	if session.Equal(w.session) {
		return nil
	}
	if err := w.settings.Save(session); err != nil {
		return err
	}
	w.session = session
	return nil
}

func (w *Workspace) Connect(url, token string) (string, error) {
	w.configMu.Lock()
	defer w.configMu.Unlock()
	if w.State().Cloud.Profile != "" {
		return "", errors.New("edit the connection in Mu/sync.json")
	}
	c, err := cloud.NewClient(url, token)
	if err != nil {
		return "", err
	}
	warning := ""
	err = w.secrets.Set(w.key(c.Endpoint), []byte(token))
	if errors.Is(err, errors.ErrUnsupported) {
		warning = "Credential storage is unavailable. Enter your token again after restarting Mu."
	} else if err != nil {
		return "", err
	}
	return warning, w.setConnection(c)
}

func (w *Workspace) setConnection(c *cloud.Client) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	session := w.session
	to, from, workspace := "", "", ""
	if c != nil {
		to = c.Endpoint
		m := c.Migration()
		from, workspace = m.From, m.Workspace
	}
	session.CloudURL, session.CloudPreviousURL, session.CloudWorkspace = to, from, workspace
	if err := w.saveLocked(session); err != nil {
		return err
	}
	w.state.Cloud = webmodel.Connection{URL: to, From: from, Workspace: workspace}
	w.startClient(c)
	return nil
}

// startClient is called during initialization or with mu held.
func (w *Workspace) startClient(c *cloud.Client) {
	if w.cancelSync != nil {
		w.cancelSync()
	}
	w.client = c
	w.state.Cloud.Connected = c != nil
	if c != nil {
		w.state.Cloud.Status = "Syncing…"
		w.RequestSync()
	}
}

func (w *Workspace) Disconnect() error {
	w.configMu.Lock()
	defer w.configMu.Unlock()
	conn := w.State().Cloud
	if conn.Profile != "" {
		return errors.New("edit the connection in Mu/sync.json")
	}
	if conn.URL != "" {
		err := w.secrets.Delete(w.key(conn.URL))
		if err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, mygo.ErrSecretNotFound) {
			return err
		}
	}
	return w.setConnection(nil)
}

func (w *Workspace) ImportSetup() {
	if w.setupFile == "" {
		return
	}
	w.configMu.Lock()
	defer w.configMu.Unlock()
	c, token, err := cloud.ReadSetup(w.setupFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		conn := w.State().Cloud
		m := c.Migration()
		save := true
		switch {
		case conn.URL == "" || conn.URL == m.From:
		case conn.URL == c.Endpoint:
			saved, readErr := w.secrets.Get(w.key(c.Endpoint))
			if readErr == nil && bytes.Equal(saved, []byte(token)) && conn.From == m.From && conn.Workspace == m.Workspace {
				save = false
			} else if conn.From == "" || conn.From != m.From {
				return
			}
		default:
			return
		}
		if save {
			err = w.secrets.Set(w.key(c.Endpoint), []byte(token))
			if err == nil {
				err = w.setConnection(c)
			}
		}
		if err == nil {
			err = os.Remove(w.setupFile)
		}
	}
	if err != nil {
		w.mu.Lock()
		w.state.Cloud.Status = "Cloud setup · " + err.Error()
		w.state.Cloud.Notice = w.state.Cloud.Status
		w.mu.Unlock()
	}
}

// Editor writes already update the timeline baseline, so the external-file
// watcher may not see them as new edits. Coalesce them before syncing.
func (w *Workspace) NoteSaved() {
	select {
	case w.edits <- struct{}{}:
	default:
	}
}

func (w *Workspace) RequestSync() {
	select {
	case w.request <- struct{}{}:
	default:
	}
}

// SharedNote binds the revision to the exact server that confirmed it.
type SharedNote struct {
	Endpoint string `json:"endpoint"`
	Revision string `json:"revision"`
}

// SyncNow waits for a fresh pass on the same worker as automatic sync.
// The current pass may have taken its snapshot before the editor flushed.
func (w *Workspace) SyncNow(ctx context.Context, sharePath string) (SharedNote, error) {
	if sharePath != "" {
		if err := store.ValidateNotePath(sharePath); err != nil {
			return SharedNote{}, err
		}
	}
	w.mu.Lock()
	client := w.client
	w.mu.Unlock()
	if client == nil {
		return SharedNote{}, errors.New("Connect Cloud sync before sharing a note.")
	}
	done := make(chan error, 1)
	select {
	case <-ctx.Done():
		return SharedNote{}, ctx.Err()
	case <-w.ctx.Done():
		return SharedNote{}, w.ctx.Err()
	case w.manual <- done:
	}
	select {
	case <-ctx.Done():
		return SharedNote{}, ctx.Err()
	case <-w.ctx.Done():
		return SharedNote{}, w.ctx.Err()
	case err := <-done:
		if err != nil || sharePath == "" {
			return SharedNote{}, err
		}
	}
	revision, err := client.NoteRevision(ctx, sharePath)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.client != client {
		return SharedNote{}, errors.New("Cloud connection changed. Share again.")
	}
	return SharedNote{Endpoint: client.Endpoint, Revision: revision}, err
}

func (w *Workspace) syncWorker() {
	defer w.workers.Done()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	debounce := time.NewTimer(0)
	debounce.Stop()
	defer debounce.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.edits:
			debounce.Reset(1500 * time.Millisecond)
			continue
		case <-debounce.C:
		case done := <-w.manual:
			debounce.Stop()
			done <- w.syncOnce()
			continue
		case <-w.request:
		case <-tick.C:
		}
		debounce.Stop()
		w.syncOnce()
	}
}

func (w *Workspace) syncOnce() error {
	w.mu.Lock()
	c := w.client
	if c == nil || w.ctx.Err() != nil {
		w.mu.Unlock()
		return errors.New("Cloud sync is not connected.")
	}
	if w.dirtyLocked("") {
		w.deferred = true
		w.state.Cloud.Status = "Waiting for pending edits."
		w.mu.Unlock()
		return errors.New("Waiting for pending edits. Try again after saving.")
	}
	ctx, cancel := context.WithCancel(w.ctx)
	w.cancelSync = cancel
	w.mu.Unlock()
	options := cloud.SyncOptions{
		Collaboration: w.Timelines, IsDirty: w.dirty,
		BeforePull: func(path string) error {
			if w.dirty(path) {
				return errors.New("waiting for pending edits")
			}
			return ctx.Err()
		},
		FrozenEventID: w.frozenFor,
	}
	result, err := c.SyncWithOptions(ctx, w.Files, w.stateFile, options)
	w.mu.Lock()
	if w.client == c && ctx.Err() == nil {
		w.state.Cloud.Notice = ""
		w.state.Cloud.Status = result.String()
		if err != nil {
			w.state.Cloud.Status = "Cloud sync · " + err.Error()
		}
		if err != nil || len(result.Copies) > 0 {
			w.state.Cloud.Notice = w.state.Cloud.Status
		}
	} else {
		err = errors.New("Sync interrupted by changes. Try again.")
	}
	// Some files may have been pulled before the cancellation.
	if result.Pulled > 0 || len(result.Copies) > 0 {
		w.state.Files++
	}
	w.cancelSync = nil
	w.mu.Unlock()
	cancel()
	return err
}

func (w *Workspace) WaitReveal(ctx context.Context, key, ack string) (cloud.Reveal, error) {
	w.mu.Lock()
	client, workspace := w.client, w.state.Cloud.Workspace
	w.mu.Unlock()
	if client == nil {
		return cloud.Reveal{}, errors.New("no connected notebook")
	}
	return client.WaitReveal(ctx, workspace, key, ack)
}

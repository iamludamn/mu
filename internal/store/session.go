package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

type Session struct {
	CloudURL         string `json:"cloudURL,omitempty"`
	CloudPreviousURL string `json:"cloudPreviousURL,omitempty"`
	CloudWorkspace   string `json:"cloudWorkspace,omitempty"`
	Current          string `json:"current"`
	Order            Order  `json:"order"`
	SidebarOpen      bool   `json:"sidebarOpen,omitempty"`
	KeySound         string `json:"keySound,omitempty"`
	Home             bool   `json:"home,omitempty"`
	List             bool   `json:"list,omitempty"`
	ZoomStep         int    `json:"zoomStep,omitempty"`
}

type SessionFile struct{ path string }

// Prepare locates private settings and optionally seeds a new workspace.
func (s *Store) Prepare(stateDir string, seedExamples bool) (SessionFile, error) {
	return s.prepare(stateDir, runtime.GOOS == "ios", seedExamples)
}

func (s *Store) prepare(stateDir string, portable, seedExamples bool) (SessionFile, error) {
	marker, err := s.workspaceMarker(stateDir, portable)
	if err != nil {
		return SessionFile{}, err
	}
	if err := s.seedOnce(marker, seedExamples); err != nil {
		return SessionFile{}, err
	}
	return SessionFile{path: marker + ".json"}, nil
}

func (s *Store) SyncStatePath(stateDir string) (string, error) {
	marker, err := s.workspaceMarker(stateDir, runtime.GOOS == "ios")
	if err != nil {
		return "", err
	}
	return marker + ".sync.db", nil
}

func (s *Store) CollabStatePath(stateDir string) (string, error) {
	marker, err := s.workspaceMarker(stateDir, runtime.GOOS == "ios")
	if err != nil {
		return "", err
	}
	return marker + ".collab.db", nil
}

func (s *Store) workspaceMarker(stateDir string, portable bool) (string, error) {
	markers := filepath.Join(stateDir, "workspaces")
	if err := os.MkdirAll(markers, 0o700); err != nil {
		return "", err
	}
	key := s.Dir()
	markerFor := func(key string) string {
		return filepath.Join(markers, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
	}
	if portable {
		// iPadOS relocates the data container and can alias /private/var as /var.
		canonical, err := filepath.EvalSymlinks(stateDir)
		if err != nil {
			return "", err
		}
		key, err = filepath.Rel(canonical, s.Dir())
		if err != nil {
			return "", err
		}
		legacy, err := filepath.Rel(stateDir, s.Dir())
		if err == nil && key != legacy {
			if err := os.Rename(markerFor(legacy), markerFor(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
		}
	}
	return markerFor(key), nil
}

func (f SessionFile) Load() (Session, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, nil
	}
	if err != nil {
		return Session{}, err
	}
	var saved Session
	if err := json.Unmarshal(data, &saved); err != nil {
		return Session{}, err
	}
	return saved, nil
}

func (f SessionFile) Save(session Session) error {
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := writeAndClose(tmp, string(data)+"\n"); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}

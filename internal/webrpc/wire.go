// Package webrpc carries workspace operations between the local host and the browser.
package webrpc

import (
	"encoding/json"
	"errors"
	"io/fs"
)

type Request struct {
	Op   string
	Data json.RawMessage
}

type Failure struct {
	Code    string
	Message string
}

type Reply struct {
	Data  json.RawMessage
	Error *Failure
}

var known = map[string]error{
	"exists": fs.ErrExist, "missing": fs.ErrNotExist, "permission": fs.ErrPermission,
}

// Register associates an application error with a wire code during initialization.
func Register(code string, err error) { known[code] = err }

func EncodeError(err error) *Failure {
	if err == nil {
		return nil
	}
	f := &Failure{Message: err.Error()}
	for code, target := range known {
		if errors.Is(err, target) {
			f.Code = code
			break
		}
	}
	return f
}

func (f *Failure) Error() string { return f.Message }
func (f *Failure) Unwrap() error { return known[f.Code] }

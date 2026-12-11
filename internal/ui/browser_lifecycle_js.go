package ui

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"syscall/js"

	"github.com/egoist/mygo"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webrpc"
)

type recoveryDraft struct {
	Edit store.FinalEdit
	Text string
}

// BindBrowserLifecycle connects the browser and native window lifecycle to
// the editor. The native host calls muFinishEditing while loopback requests
// are still available. Browsers can prohibit synchronous requests on exit.
func (a *App) BindBrowserLifecycle(persist func() error) {
	win := js.Global()
	doc := win.Get("document")
	prefix := fmt.Sprintf("mu-draft-%x-", sha256.Sum256([]byte(a.files.Dir())))
	key := prefix + rand.Text()
	a.recoverBrowserDrafts(prefix)

	var staged string
	preserve := func() bool {
		if a.draft == nil {
			return true
		}
		if a.page != nil {
			a.page.inputMethod.UnmarkText()
		}
		a.edited()
		previous, pending, dirty := a.draft.PendingEdit()
		if !dirty {
			return true
		}
		edit := store.NewFinalEdit(a.current, previous, pending)
		if staged == edit.ResultHash {
			return true
		}
		data, err := json.Marshal(recoveryDraft{edit, pending})
		saved := err == nil && withLocalStorage(func(storage js.Value) {
			storage.Call("setItem", key, string(data))
		})
		queued := webrpc.Keepalive("store.savePatch", edit)
		if saved {
			staged = edit.ResultHash
		}
		return saved || queued
	}
	finish := func() error {
		if err := a.FinishEditing(); err != nil {
			preserve()
			return err
		}
		staged = ""
		withLocalStorage(func(storage js.Value) { storage.Call("removeItem", key) })
		return persist()
	}
	win.Set("muFinishEditing", js.FuncOf(func(js.Value, []js.Value) any {
		var err error
		mygo.RunOnMain(func() { err = finish() })
		if err != nil {
			return err.Error()
		}
		return ""
	}))

	win.Call("addEventListener", "blur", js.FuncOf(func(js.Value, []js.Value) any {
		mygo.RunOnMain(func() { a.report(finish()) })
		return nil
	}))
	doc.Call("addEventListener", "visibilitychange", js.FuncOf(func(js.Value, []js.Value) any {
		mygo.RunOnMain(func() {
			if doc.Get("hidden").Bool() {
				a.report(finish())
			} else {
				a.Refresh()
				a.wake()
			}
		})
		return nil
	}))
	onDismiss := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		mygo.RunOnMain(func() {
			if !preserve() && e.Get("type").String() == "beforeunload" {
				e.Call("preventDefault")
				e.Set("returnValue", "Unsaved note")
			}
		})
		return nil
	})
	win.Call("addEventListener", "beforeunload", onDismiss)
	win.Call("addEventListener", "pagehide", onDismiss)
}

// The workspace may still work in a browser that disables local storage.
func withLocalStorage(fn func(js.Value)) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	fn(js.Global().Get("localStorage"))
	return true
}

func (a *App) recoverBrowserDrafts(prefix string) {
	recovered := false
	withLocalStorage(func(storage js.Value) {
		for i := storage.Get("length").Int() - 1; i >= 0; i-- {
			key := storage.Call("key", i).String()
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			var draft recoveryDraft
			if err := json.Unmarshal([]byte(storage.Call("getItem", key).String()), &draft); err != nil {
				a.report(fmt.Errorf("could not read a recovered draft: %w", err))
				continue
			}
			err := webrpc.Call("store.savePatch", draft.Edit, nil)
			if errors.Is(err, store.ErrConflict) || errors.Is(err, fs.ErrNotExist) {
				// Another program edited, moved or deleted the file while this
				// tab was closed. Keep their version and preserve the draft.
				name := fmt.Sprintf("%s (recovered %s).md", strings.TrimSuffix(path.Base(draft.Edit.Path), path.Ext(draft.Edit.Path)), strings.TrimPrefix(key, prefix))
				err = a.files.Create(name, draft.Text)
				if errors.Is(err, fs.ErrExist) {
					if body, readErr := a.files.Read(name); readErr == nil && body == draft.Text {
						err = nil
					}
				}
				if err == nil {
					a.notice = "Recovered unsaved changes in " + name
				}
			}
			if err != nil {
				a.report(fmt.Errorf("could not restore the draft for %s: %w", draft.Edit.Path, err))
				continue
			}
			storage.Call("removeItem", key)
			recovered = true
		}
	})
	if recovered {
		a.Refresh()
	}
}

// Command web is Mu's browser client. Files and credentials stay with its native host.
package main

import (
	"fmt"
	"net/http"
	"net/url"
	"syscall/js"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
	"github.com/iamludamn/mu/internal/store"
	mu "github.com/iamludamn/mu/internal/ui"
	"github.com/iamludamn/mu/internal/webmodel"
	"github.com/iamludamn/mu/internal/webrpc"
)

// The companion reads image bytes without sharing browser cookies with image hosts.
type imageTransport struct{ endpoint string }

func (t imageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	target, err := url.Parse(t.endpoint + "?url=" + url.QueryEscape(req.URL.String()))
	if err != nil {
		return nil, err
	}
	proxy := req.Clone(req.Context())
	proxy.URL = target
	return http.DefaultTransport.RoundTrip(proxy)
}

func run() error {
	var boot webmodel.Bootstrap
	if err := webrpc.Call("workspace.open", nil, &boot); err != nil {
		return err
	}
	global := js.Global()
	doc := global.Get("document")
	global.Set("muHostPlatform", boot.Platform)
	base := global.Get("URL").New("image", doc.Get("baseURI")).Get("href").String()
	netimage.SetClient(&http.Client{Transport: imageTransport{base}, Timeout: 35 * time.Second})
	var win *mygo.Window
	app, err := mu.New(store.NewWebStore(boot.Directory), func() {
		if win != nil {
			win.Invalidate()
		}
	}, boot.Session)
	if err != nil {
		return err
	}
	last := boot.Session
	persist := func() error {
		session := app.Session()
		if session.Equal(last) {
			return nil
		}
		if err := webrpc.Call("workspace.saveSession", session, nil); err != nil {
			return err
		}
		last = session
		return nil
	}
	mygo.App.SetName("Mu")
	mygo.App.SetLanguages("en")
	mygo.Theme.SetSource(mygo.ThemeLight)
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "Mu", BackgroundColor: "#F1F1F1", Content: ui.View(func(c *ui.Context) {
			app.View(c)
			if err := persist(); err != nil {
				global.Get("console").Call("warn", err.Error())
			}
		})})
		app.StartBrowserWorkspace(boot.State)
		app.BindBrowserLifecycle(persist)
		zoom := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) == 1 {
				app.AdjustZoom(args[0].Int())
				win.Invalidate()
			}
			return nil
		})
		global.Set("muAdjustZoom", zoom)
		doc.Call("getElementById", "loading").Set("hidden", true)
	})
	return mygo.App.Run()
}

func main() {
	if err := run(); err != nil {
		status := js.Global().Get("document").Call("getElementById", "loading")
		status.Set("hidden", false)
		status.Set("textContent", fmt.Sprintf("Mu could not open this workspace. %v", err))
	}
}

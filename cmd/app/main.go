package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/webhost"
	"github.com/iamludamn/mu/internal/webworkspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type clientMode int

const (
	windowClient clientMode = iota
	browserClient
	desktopHelper
)

func run(dir string, useProfileFolder bool, mode clientMode, listen string) error {
	mygo.App.SetName("Mu")
	workspace, err := webworkspace.OpenWorkspace(dir, useProfileFolder)
	if err != nil {
		return err
	}
	defer workspace.Close()
	start := webhost.Start
	if mode == desktopHelper {
		start = webhost.StartDesktop
	}
	host, err := start(workspace, listen)
	if err != nil {
		return err
	}
	defer host.Close()
	if mode != windowClient {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if mode == desktopHelper {
			// Electron owns the write end. EOF also releases the workspace
			// after an unexpected parent exit, including on Windows.
			go func() {
				_, _ = io.Copy(io.Discard, os.Stdin)
				stop()
			}()
		}
		if _, err := fmt.Fprintln(os.Stdout, host.URL); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}
	mygo.App.SetLanguages("en")
	mygo.Theme.SetSource(mygo.ThemeLight)
	mygo.App.WhenReady(func() {
		var area mygo.Rectangle
		if runtime.GOOS != "ios" {
			display := mygo.Screen.PrimaryDisplay()
			area = display.WorkArea
			if area.Width <= 0 || area.Height <= 0 {
				area = display.Bounds
			}
		}
		width, height := paperWindowSize(area)
		waylandHint := runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != ""
		nativeURL := host.URL + "?native"
		origin, _ := url.Parse(nativeURL)
		window := mygo.NewWindow(mygo.WindowOptions{
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 44, TrafficLightPosition: &mygo.Point{X: 16, Y: 18},
			Page:  mygo.PageOptions{TrustedOrigins: []string{origin.Scheme + "://" + origin.Host}},
			Title: "Mu", Width: width, Height: height, MinWidth: min(440, width), MinHeight: min(360, height),
			DisableResize: waylandHint, AutoHideMenuBar: true,
			BackgroundColor: "#F1F1F1", URL: nativeURL,
		})
		window.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
			if strings.SplitN(e.URL, "#", 2)[0] != nativeURL {
				e.PreventDefault()
			}
		})
		window.OnFocus(func() {
			if waylandHint {
				waylandHint = false
				window.SetResizable(true)
			}
		})
		if runtime.GOOS == "darwin" {
			bindZoomMenu(mygo.App.Menu(), func(step int) { _, _ = window.Page().Eval("window.muAdjustZoom?.(" + strconv.Itoa(step) + ")") })
		}
		flush := func(script string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			value, err := window.Page().EvalContext(ctx, script)
			if err != nil {
				return err
			}
			if message, ok := value.(string); ok && message != "" {
				return errors.New(message)
			}
			return nil
		}
		window.OnClose(func(e *mygo.CloseEvent) {
			if err := flush("window.muFinishWindow?.() || ''"); err != nil {
				log.Print(err)
				e.PreventDefault()
			}
		})
		if runtime.GOOS == "ios" {
			mygo.App.OnDidBecomeActive(workspace.ImportSetup)
			suspend := func() {
				if err := flush("window.muFinishEditing?.() || ''"); err != nil {
					log.Print(err)
				}
			}
			mygo.App.OnDidResignActive(suspend)
			mygo.Power.OnSuspend(suspend)
		}
	})
	return mygo.App.Run()
}

// AppKit routes these shortcuts through the View menu before the native editor.
func bindZoomMenu(menu *mygo.Menu, adjust func(int)) {
	steps := map[mygo.MenuRole]int{mygo.RoleZoomOut: -1, mygo.RoleResetZoom: 0, mygo.RoleZoomIn: 1}
	for _, group := range menu.Items() {
		if group.Role != mygo.RoleViewMenu {
			continue
		}
		for _, item := range group.Submenu {
			if step, ok := steps[item.Role]; ok {
				item.Click = func(*mygo.MenuItem, *mygo.Window) { adjust(step) }
			}
		}
	}
}

func paperWindowSize(area mygo.Rectangle) (int, int) {
	// A4 is 210 by 297 mm, or 70 by 99 in any display unit.
	height := 990
	if area.Height > 0 {
		height = min(1089, max(1, area.Height*9/10))
	}
	if area.Width > 0 {
		height = min(height, max(1, area.Width*9/10*99/70))
	}
	return max(1, (height*70+49)/99), height
}

func defaultNotesDir(macBundle bool) (string, error) {
	if macBundle {
		// Finder launches application bundles with / as their working directory.
		if cwd, _ := os.Getwd(); cwd == "/" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			return filepath.Join(home, "notes"), nil
		}
	}
	return "./notes", nil
}

func main() {
	// Packaging runs the binary to emit MyGo bindings, before there is a
	// user-selected workspace or a browser window.
	if os.Getenv("MYGO_GENERATE") != "" {
		if err := mygo.App.Run(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if runtime.GOOS == "ios" {
		documents, err := mygo.App.Path(mygo.PathDocuments)
		if err != nil {
			log.Fatal(err)
		}
		if err := run(filepath.Join(documents, "notes"), false, windowClient, "127.0.0.1:0"); err != nil {
			log.Fatal(err)
		}
		return
	}
	defaultDir, err := defaultNotesDir(runtime.GOOS == "darwin" && mygo.App.IsPackaged())
	if err != nil {
		log.Fatal(err)
	}
	dir := flag.String("dir", defaultDir, "local Markdown notes folder")
	browserOnly := flag.Bool("web", false, "serve the client for a browser and print its private local URL")
	bridge := flag.Bool("mcp", false, "serve the configured self-hosted Mu notebook over MCP stdio")
	helper := flag.Bool("desktop-host", false, "serve the Electron workspace until its parent closes stdin")
	listen := flag.String("web-listen", "127.0.0.1:0", "loopback IP address and port for the workspace")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Mu · Local Markdown notes\nUsage: mdnote [-dir folder] [-web]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *bridge {
		if err := runBridge(); err != nil {
			log.Fatal(err)
		}
		return
	}
	useProfileFolder := true
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "dir" {
			useProfileFolder = false
		}
	})
	mode := windowClient
	switch {
	case *helper:
		mode = desktopHelper
		if useProfileFolder {
			// A packaged desktop launch has no user-selected working directory.
			// OpenWorkspace can still override this with the saved sync folder.
			home, err := os.UserHomeDir()
			if err != nil {
				log.Fatal(err)
			}
			*dir = filepath.Join(home, "notes")
		}
	case *browserOnly:
		mode = browserClient
	}
	if err := run(*dir, useProfileFolder, mode, *listen); err != nil {
		log.Fatal(err)
	}
}

// The stdio process must not open or lock the editor's local workspace.
func runBridge() error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	profile, err := cloud.LoadConfig(filepath.Join(dir, "Mu"))
	if err != nil {
		return err
	}
	if profile == nil {
		return errors.New("Mu MCP requires a self-hosted sync.json profile")
	}
	client, err := profile.Client()
	if err != nil {
		return err
	}
	return backend.RunBridge(context.Background(), client, &mcp.StdioTransport{}, func(ctx context.Context, path string) (string, error) {
		return webhost.DesktopLink(ctx, profile.Directory, client.Endpoint, path)
	})
}

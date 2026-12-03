package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
	mu "github.com/iamludamn/mu/internal/ui"
)

func run(dir string, useProfileFolder bool) error {
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	configDir := filepath.Join(config, "Mu")
	var profile *cloud.Config
	var setupFile string
	if runtime.GOOS == "ios" {
		setupFile = filepath.Join(filepath.Dir(dir), "mu-sync.json")
	} else {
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
		return err
	}
	defer files.Close()
	if !profile.Matches(files.Dir()) {
		profile = nil
	}
	seedExamples := profile == nil
	if setupFile != "" {
		_, err := os.Lstat(setupFile)
		seedExamples = errors.Is(err, os.ErrNotExist)
	}
	settings, err := files.Prepare(configDir, seedExamples)
	if err != nil {
		return err
	}
	lastSaved, err := settings.Load()
	if err != nil {
		log.Printf("Could not read workspace settings: %v", err)
	}
	theme.LoadSatoshi(configDir)
	var window *mygo.Window
	app, err := mu.New(files, func() { window.Invalidate() }, lastSaved)
	if err != nil {
		return err
	}
	stateFile, err := files.SyncStatePath(configDir)
	if err != nil {
		return err
	}
	defer app.StopCloud()
	mygo.App.SetName("Mu")
	mygo.App.SetLanguages("en")
	var background string
	app.ThemeChanged = func(scheme theme.Scheme) {
		source := mygo.ThemeLight
		color := scheme.UI.Background
		background = fmt.Sprintf("#%02X%02X%02X", color.R, color.G, color.B)
		if scheme.UI.Dark {
			source = mygo.ThemeDark
		}
		mygo.Theme.SetSource(source)
		if window != nil {
			if err := window.SetBackgroundColor(background); err != nil {
				log.Print(err)
			}
		}
	}
	app.ThemeChanged(app.Scheme())
	save := func(session store.Session) error {
		if session != lastSaved {
			if err := settings.Save(session); err != nil {
				return err
			}
			lastSaved = session
		}
		return nil
	}
	persist := func() {
		if err := save(app.Session()); err != nil {
			log.Printf("Could not save workspace settings: %v", err)
		}
	}
	mygo.App.WhenReady(func() {
		lastView := lastSaved
		var area mygo.Rectangle
		if runtime.GOOS != "ios" {
			display := mygo.Screen.PrimaryDisplay()
			area = display.WorkArea
			if area.Width <= 0 || area.Height <= 0 {
				area = display.Bounds
			}
		}
		width, height := paperWindowSize(area)
		// On Wayland the compositor chooses placement when the surface is first
		// mapped. Release the initial size hint as soon as the window has focus.
		initialSizeHint := runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != ""
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Mu", Width: width, Height: height, MinWidth: min(440, width), MinHeight: min(360, height),
			DisableResize: initialSizeHint,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 40, AutoHideMenuBar: true,
			TrafficLightPosition: &mygo.Point{X: 12, Y: 13},
			BackgroundColor:      background, Content: ui.View(func(c *ui.Context) {
				app.View(c)
				if session := app.Session(); session != lastView {
					lastView = session
					persist()
				}
			}),
		})
		app.StartCloud(stateFile, profile, setupFile, save)
		if setupFile != "" {
			mygo.App.OnDidBecomeActive(func() { app.ImportCloudSetup(setupFile, save) })
		}
		if runtime.GOOS == "darwin" {
			bindZoomMenu(mygo.App.Menu(), app.AdjustZoom)
		}
		window.OnFocus(func() {
			if initialSizeHint {
				initialSizeHint = false
				window.SetResizable(true)
			}
			app.Refresh()
			window.Invalidate()
		})
		flush := func() {
			persist()
			if err := app.Flush(); err != nil {
				log.Print(err)
				window.Invalidate()
			}
		}
		window.OnBlur(flush)
		if runtime.GOOS == "ios" {
			mygo.App.OnDidResignActive(flush)
			mygo.Power.OnSuspend(flush)
			mygo.Power.OnResume(func() {
				app.Refresh()
				window.Invalidate()
			})
		}
		window.OnClose(func(e *mygo.CloseEvent) {
			persist()
			if err := app.Flush(); err != nil {
				e.PreventDefault()
				window.Invalidate()
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	persist()
	return app.Flush()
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
	if runtime.GOOS == "ios" {
		documents, err := mygo.App.Path(mygo.PathDocuments)
		if err != nil {
			log.Fatal(err)
		}
		if err := run(filepath.Join(documents, "notes"), false); err != nil {
			log.Fatal(err)
		}
		return
	}
	defaultDir, err := defaultNotesDir(runtime.GOOS == "darwin" && mygo.App.IsPackaged())
	if err != nil {
		log.Fatal(err)
	}
	dir := flag.String("dir", defaultDir, "local Markdown notes folder")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Mu · Local Markdown notes\nUsage: mdnote [-dir folder]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	useProfileFolder := true
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "dir" {
			useProfileFolder = false
		}
	})
	if err := run(*dir, useProfileFolder); err != nil {
		log.Fatal(err)
	}
}

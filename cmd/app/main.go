package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	mu "github.com/iamludamn/mu/internal/ui"
)

func run(dir string) error {
	files, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer files.Close()
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	if err := files.SeedOnce(filepath.Join(config, "Mu")); err != nil {
		return err
	}
	var window *mygo.Window
	app, err := mu.New(files, func() { window.Invalidate() })
	if err != nil {
		return err
	}
	mygo.App.SetName("Mu")
	mygo.App.SetLanguages("zh-Hans")
	mygo.Theme.SetSource(mygo.ThemeLight)
	app.ThemeChanged = func(dark bool) {
		source := mygo.ThemeLight
		if dark {
			source = mygo.ThemeDark
		}
		mygo.Theme.SetSource(source)
	}
	mygo.App.WhenReady(func() {
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Mu", Width: 1200, Height: 800, MinWidth: 440, MinHeight: 360,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 40, AutoHideMenuBar: true,
			BackgroundColor: "#FFFFFF", Content: ui.View(app.View),
		})
		window.OnFocus(func() {
			app.Refresh()
			window.Invalidate()
		})
		flush := func() {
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
			if err := app.Flush(); err != nil {
				e.PreventDefault()
				window.Invalidate()
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	return app.Flush()
}

func main() {
	if runtime.GOOS == "ios" {
		documents, err := mygo.App.Path(mygo.PathDocuments)
		if err != nil {
			log.Fatal(err)
		}
		if err := run(filepath.Join(documents, "notes")); err != nil {
			log.Fatal(err)
		}
		return
	}
	dir := flag.String("dir", "./notes", "本地 Markdown 笔记目录")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Mu · 本地 Markdown 笔记\n用法：mdnote [-dir 目录]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dir); err != nil {
		log.Fatal(err)
	}
}

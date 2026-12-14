//go:build (linux && !android) || (darwin && !ios)

package render

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// The source keeps ordinary Go-only builds usable without npm. Release builds
// include the bundled editor parser, styles, allowlist and PNG implementation.
//
//go:embed client
var client embed.FS

var busy = make(chan struct{}, 1)

func Browser(local bool) (string, error) {
	path := os.Getenv("MU_CHROMIUM")
	if local && path == "" {
		for _, p := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/chromium", "/usr/bin/google-chrome"} {
			if _, err := os.Stat(p); err == nil {
				path = p
				break
			}
		}
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("PNG export requires MU_CHROMIUM set to an absolute Chrome or Chromium executable path on the rendering host")
	}
	if _, err := exec.LookPath(path); err != nil {
		return "", errors.New("MU_CHROMIUM does not point to an executable browser")
	}
	return path, nil
}

func Run(ctx context.Context, browser string, input Input) (*Output, error) {
	select {
	case busy <- struct{}{}:
		defer func() { <-busy }()
	default:
		return nil, errors.New("PNG renderer busy. Retry shortly")
	}
	bundle, err := client.ReadFile("client/bundle.js")
	if err != nil {
		return nil, errors.New("PNG renderer not bundled. Run python3 scripts/build-web.py before building Mu")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "mu-render-")
	if err != nil {
		return nil, errors.New("cannot create isolated browser profile")
	}
	defer os.RemoveAll(dir)
	// Use anonymous DevTools pipes, never a listener, file URL or shared profile.
	cmd := exec.CommandContext(ctx, browser,
		"--headless", "--remote-debugging-pipe", "--user-data-dir="+dir+"/profile",
		"--no-first-run", "--disable-extensions", "--disable-background-networking",
		"--disable-component-update", "--disable-sync", "--disable-breakpad",
		"--no-proxy-server", "--host-resolver-rules=MAP * ~NOTFOUND",
		"--password-store=basic", "--use-mock-keychain", "--disable-gpu",
		"--hide-scrollbars", "about:blank")
	// Contain a hung renderer and its child processes in our own group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "CFFIXED_USER_HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}
	in, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	defer write.Close()
	read, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer read.Close()
	defer out.Close()
	cmd.ExtraFiles = []*os.File{in, out}
	if err = cmd.Start(); err != nil {
		return nil, errors.New("could not start Chromium. Check MU_CHROMIUM")
	}
	in.Close()
	out.Close()
	defer func() { write.Close(); cancel(); cmd.Wait() }()
	// A wedged descendant may still hold its inherited descriptors.
	stop := context.AfterFunc(ctx, func() { read.Close(); write.Close() })
	defer stop()
	value, err := evaluate(read, write, bundle, input)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if value.Error != "" {
		return nil, fmt.Errorf("export: %s", value.Error)
	}
	return value, nil
}

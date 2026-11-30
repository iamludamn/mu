package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestDefaultNotesDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if got, err := defaultNotesDir(true); err != nil || got != "./notes" {
		t.Fatalf("custom working directory: got %q, %v", got, err)
	}
	if filepath.Separator != '/' {
		return
	}
	t.Chdir("/")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := defaultNotesDir(true); err != nil || got != filepath.Join(home, "notes") {
		t.Fatalf("Finder launch: got %q, %v", got, err)
	}
	if got, err := defaultNotesDir(false); err != nil || got != "./notes" {
		t.Fatalf("command-line launch: got %q, %v", got, err)
	}
}

func TestPaperWindowSize(t *testing.T) {
	for _, area := range []mygo.Rectangle{
		{Width: 1920, Height: 1054}, {Width: 1366, Height: 728},
		{Width: 390, Height: 844}, {Width: 320, Height: 480},
		{Width: 3840, Height: 2160}, {},
	} {
		width, height := paperWindowSize(area)
		if width >= height || math.Abs(float64(width)-float64(height)*70/99) > 0.5 {
			t.Fatalf("work area %v produced %d × %d", area, width, height)
		}
		if area.Width > 0 && width > area.Width*9/10 || area.Height > 0 && height > area.Height*9/10 {
			t.Fatalf("window exceeds its work area %v", area)
		}
	}
}

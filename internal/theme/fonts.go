package theme

import (
	"embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/*.otf fonts/*-OFL.txt
var fontFiles embed.FS

const (
	proseLatin = "Mu Sans"
	proseHan   = "Mu Han"
)

// PrepareFonts registers Inter 4.1 and Source Han Sans 2.005R under Mu's aliases.
// On macOS, mygo picks the nearest registered descriptor by weight and slant,
// then puts the Han descriptor in the Latin face's cascade. This lets Markdown
// strong text request 700 and use the original SemiBold and Medium outlines.
var PrepareFonts = sync.OnceValue(func() error {
	for _, face := range []struct{ file, family string }{
		{"Inter-Regular.otf", proseLatin},
		{"Inter-Italic.otf", proseLatin},
		{"Inter-SemiBold.otf", proseLatin},
		{"Inter-SemiBoldItalic.otf", proseLatin},
		{"SourceHanSansCN-Regular.otf", proseHan},
		{"SourceHanSansCN-Medium.otf", proseHan},
	} {
		data, err := fontFiles.ReadFile("fonts/" + face.file)
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, face.family); err != nil {
			return fmt.Errorf("register %s: %w", face.file, err)
		}
	}
	return nil
})

// LoadSatoshi registers a user's original Fontshare files for this process.
func LoadSatoshi(configDir string) {
	for _, style := range []string{"Regular", "Italic", "Bold", "BoldItalic"} {
		name := "Satoshi-" + style + ".otf"
		data, err := os.ReadFile(filepath.Join(configDir, "fonts", name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = ui.RegisterFont(data, "Satoshi")
		}
		if err != nil {
			log.Printf("Could not load %s: %v", name, err)
		}
	}
}

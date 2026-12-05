package theme

import (
	"embed"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/SourceHanSerifCN-*.otf fonts/SourceHanSerif-OFL.txt
var fontFiles embed.FS

var PrepareFonts = sync.OnceValue(func() error {
	for _, file := range []string{"SourceHanSerifCN-Regular.otf", "SourceHanSerifCN-Bold.otf"} {
		data, err := fontFiles.ReadFile("fonts/" + file)
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, "Source Han Serif CN"); err != nil {
			return err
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

// ProseFont lets Core Text select the weight of the Han fallback on macOS.
var ProseFont = func() string {
	if runtime.GOOS == "darwin" {
		return "Satoshi, system-ui"
	}
	return "Satoshi, system-ui, PingFang SC, Microsoft YaHei, Noto Sans CJK SC, Source Han Serif CN, sans-serif"
}()

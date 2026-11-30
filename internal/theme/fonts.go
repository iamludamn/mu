package theme

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/NotoSerifSC-Regular.otf fonts/NotoSerifSC-Bold.otf fonts/LICENSE
var fontFiles embed.FS

var PrepareFonts = sync.OnceValue(func() error {
	for _, family := range ui.FontFamilies() {
		switch family.Name {
		case "Songti SC", "STSong", "Noto Serif CJK SC", "Source Han Serif SC", "Noto Serif SC":
			return nil
		}
	}
	for _, name := range []string{"NotoSerifSC-Regular.otf", "NotoSerifSC-Bold.otf"} {
		data, err := fontFiles.ReadFile("fonts/" + name)
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, "Noto Serif SC"); err != nil {
			return err
		}
	}
	return nil
})

package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/collab"
)

type visualFrame struct {
	im     *image.RGBA
	caret  ui.Rect // active visual row in window coordinates
	scroll float64
}

type visualOracle struct {
	t             *testing.T
	app           *App
	tt            *ui.Tester
	observe       func()
	paintedCaret  ui.Rect
	paintedScroll float64
}

func newVisualOracle(t *testing.T, source string, width, height, zoom int) *visualOracle {
	o := &visualOracle{t: t, app: writingApp(t, source)}
	o.app.AdjustZoom(zoom)
	// The tester can redraw without rebuilding View, or rebuild several
	// times before one paint. At the end of each paint, Image() still holds
	// the previously presented frame. Pair it with that frame's geometry:
	// input dispatch may already have moved the live caret or scroll.
	o.tt = ui.NewTesterWith(func(c *ui.Context) {
		o.app.View(c)
		ui.Box(c.Key("audit paint observer")).Absolute().Top(0).Left(0).Size(1, 1).
			ZIndex(100).IgnoreInput(true).Draw(func(p *ui.Painter, _ ui.Rect) {
			// Register for MyGo's partial repaints too. The virtual clock
			// never advances, so this timer cannot request an idle frame.
			p.After(time.Hour)
			if o.observe != nil {
				o.observe()
			}
			st := &o.app.page.state
			o.paintedScroll = st.ScrollY()
			o.paintedCaret = ui.Rect{}
			first, last := st.VisibleLines()
			line := st.Buffer.Pos(st.Cursor()).Line
			if st.Focused() && line >= first && line <= last {
				origin := o.app.page.input.Bounds(c)
				r, ok := st.Rect(st.Cursor())
				if ok {
					o.paintedCaret = ui.Rect{Y: (origin.Y + r.Y) * c.Zoom(), H: r.H * c.Zoom()}
				}
			}
		})
	}, width, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	return o
}

func (o *visualOracle) capture() visualFrame {
	return visualFrame{o.tt.Image(), o.paintedCaret, o.paintedScroll}
}

func (o *visualOracle) fail(reason string, region image.Rectangle, frames ...*image.RGBA) {
	o.t.Helper()
	if root := os.Getenv("MU_VISUAL_AUDIT_DUMP"); root != "" {
		dir := filepath.Join(root, filepath.FromSlash(o.t.Name()))
		if err := os.MkdirAll(dir, 0755); err != nil {
			o.t.Fatal(err)
		}
		save := func(name string, im *image.RGBA) {
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				o.t.Fatal(err)
			}
			err = png.Encode(f, im)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				o.t.Fatalf("write %s: %v / %v", name, err, closeErr)
			}
		}
		for i, im := range frames {
			save(fmt.Sprintf("frame_%d.png", i), im)
		}
		diff := image.NewRGBA(frames[0].Bounds())
		draw.Draw(diff, diff.Bounds(), frames[0], diff.Rect.Min, draw.Src)
		region = region.Intersect(diff.Bounds())
		changed := false
		red := color.RGBA{255, 0, 0, 255}
		for y := region.Min.Y; y < region.Max.Y; y++ {
			for x := region.Min.X; x < region.Max.X; x++ {
				if len(frames) > 1 && frames[0].RGBAAt(x, y) != frames[1].RGBAAt(x, y) {
					changed = true
					diff.SetRGBA(x, y, red)
				}
			}
		}
		// A geometry or scheduling failure can have identical raster frames.
		if !changed {
			for x := region.Min.X; x < region.Max.X; x++ {
				diff.SetRGBA(x, region.Min.Y, red)
				diff.SetRGBA(x, region.Max.Y-1, red)
			}
			for y := region.Min.Y; y < region.Max.Y; y++ {
				diff.SetRGBA(region.Min.X, y, red)
				diff.SetRGBA(region.Max.X-1, y, red)
			}
		}
		save("diff.png", diff)
		o.t.Logf("visual evidence: %s", dir)
	}
	o.t.Fatalf("%s in %v", reason, region)
}

func rowPixels(im *image.RGBA, y, left, right int) []byte {
	i := im.PixOffset(left, y)
	return im.Pix[i : i+4*(right-left)]
}

func TestVisualAuditInactiveCaret(t *testing.T) {
	const source = "Prose\n\n[link](https://example.org/path)\n\n| Header |\n| --- |\n| Cell contents |\n"
	for _, tc := range []struct {
		name string
		at   int
	}{
		{"prose", len("Prose")},
		{"link source", strings.Index(source, "/path") + len("/path")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newVisualOracle(t, source, 920, 740, 0)
			tt, st := o.tt, &o.app.page.state
			at := tc.at
			st.Select(at, at)
			tt.Frame()
			active := tt.Image()
			body, ok := tt.Find("Note body")
			if !ok || !st.Focused() {
				t.Fatal("note body did not take focus")
			}
			row := caretRect(t, st, at)
			x, y := float64(body.X+row.X), float64(body.Y+row.Y)
			region := image.Rect(int(math.Floor(x))-2, int(math.Ceil(y))+1, int(math.Ceil(x))+2, int(math.Floor(y+float64(row.H)))-1)
			caretRows := func(frame *image.RGBA) int {
				// A caret is a continuous vertical stroke, even at 65% opacity
				// on blur. Scattered dark pixels from nearby glyphs don't count.
				longest := 0
				for x := region.Min.X; x < region.Max.X; x++ {
					run := 0
					for y := region.Min.Y; y < region.Max.Y; y++ {
						c := frame.RGBAAt(x, y)
						if max(c.R, c.G, c.B) <= 150 {
							run++
							longest = max(longest, run)
						} else {
							run = 0
						}
					}
				}
				return longest
			}
			if caretRows(active) < region.Dy()*3/4 {
				o.fail("active caret missing", region, active)
			}
			tt.SetFocused(false)
			inactive := tt.Image()
			if caretRows(inactive) < region.Dy()*3/4 {
				o.fail("caret disappeared on window blur", region, active, inactive)
			}
			if got := caretRect(t, st, at); got != row {
				t.Fatalf("window blur moved the caret from %+v to %+v", row, got)
			}
			if accepting, _ := tt.TextInputActive(); accepting || st.Focused() {
				t.Fatal("unfocused editor still accepts keyboard input")
			}
			tt.Advance(1500 * time.Millisecond)
			o.identical("inactive caret blinked", inactive, tt.Image(), region)
			tt.SetFocused(true)
			if !st.Focused() || st.Cursor() != at || caretRows(tt.Image()) < region.Dy()*3/4 {
				t.Fatal("caret did not return to editing in place")
			}
			if err := tt.Click("Cell contents"); err != nil {
				t.Fatal(err)
			}
			if st.Focused() || o.app.page.cell == nil {
				t.Fatal("table cell did not take focus from the body")
			}
			tt.SetFocused(false)
			if st.ShowingInactiveCaret() || caretRows(tt.Image()) >= region.Dy()*3/4 {
				o.fail("body caret shown after a table cell took focus", region, active, tt.Image())
			}
		})
	}
}

func (o *visualOracle) identical(label string, a, b *image.RGBA, region image.Rectangle) {
	o.t.Helper()
	if a.Bounds() != b.Bounds() {
		o.fail(label+": frame resized", region, a, b)
	}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		if !bytes.Equal(rowPixels(a, y, region.Min.X, region.Max.X), rowPixels(b, y, region.Min.X, region.Max.X)) {
			o.fail(fmt.Sprintf("%s (first changed row %d)", label, y), region, a, b)
		}
	}
}

// Four changed pixels in a 16x4 tile catch disappearing horizontal or
// vertical strokes. The entire unmasked tile must return to its old value,
// even if other parts of the screen continue changing.
func revertedTile(seq []visualFrame) image.Rectangle {
	first, middle, last := seq[0], seq[1], seq[len(seq)-1]
	if first.scroll != last.scroll {
		return image.Rectangle{}
	}
	bounds := first.im.Bounds()
	const width, height = 16, 4
	changes := make([]int, (bounds.Dx()+width-1)/width)
	for top := bounds.Min.Y; top < bounds.Max.Y; top += height {
		clear(changes)
		bottom := min(top+height, bounds.Max.Y)
	rows:
		for y := top; y < bottom; y++ {
			for _, f := range seq {
				if f.caret.H > 0 && float32(y+1) > f.caret.Y && float32(y) < f.caret.Y+f.caret.H {
					continue rows
				}
			}
			a := rowPixels(first.im, y, bounds.Min.X, bounds.Max.X)
			b := rowPixels(middle.im, y, bounds.Min.X, bounds.Max.X)
			c := rowPixels(last.im, y, bounds.Min.X, bounds.Max.X)
			if bytes.Equal(a, b) && bytes.Equal(a, c) {
				continue
			}
			for tile := range changes {
				if changes[tile] < 0 {
					continue
				}
				left := tile * width * 4
				right := min(left+width*4, len(a))
				if !bytes.Equal(a[left:right], c[left:right]) {
					changes[tile] = -1
					continue
				}
				if bytes.Equal(a[left:right], b[left:right]) {
					continue
				}
				for i := left; i < right; i += 4 {
					if !bytes.Equal(a[i:i+4], b[i:i+4]) {
						changes[tile]++
					}
				}
			}
		}
		for tile, n := range changes {
			if n >= 4 {
				left := bounds.Min.X + width*tile
				return image.Rect(left, top, min(left+width, bounds.Max.X), bottom)
			}
		}
	}
	return image.Rectangle{}
}

// Trace one direction of an interaction. Deliberate inverse actions (cancel,
// backspace, closing a panel) start a fresh trace and get an identity check.
func (o *visualOracle) trace(label string, upper image.Rectangle, action func()) {
	o.t.Helper()
	base := o.capture()
	var history []visualFrame
	o.observe = func() {
		f := o.capture()
		if !upper.Empty() && f.scroll == base.scroll {
			o.identical(label+" changed pixels above edit", base.im, f.im, upper)
		}
		history = append(history, f)
		if len(history) > 4 {
			history = history[1:]
		}
		for n := 3; n <= len(history); n++ {
			seq := history[len(history)-n:]
			if r := revertedTile(seq); !r.Empty() {
				var images []*image.RGBA
				for _, f := range seq {
					images = append(images, f.im)
				}
				o.fail(label+" flashed", r, images...)
			}
		}
	}
	defer func() { o.observe = nil }()
	action()
	// Also observe two idle frames at the Tester's frozen clock. A continually
	// requested relayout can otherwise look identical in a single screenshot.
	settled := o.capture()
	o.tt.Frame()
	firstIdle := o.capture()
	o.identical(label+" changed on idle", settled.im, firstIdle.im, settled.im.Bounds())
	o.tt.Frame()
	o.observe()
	now := o.capture()
	o.identical(label+" did not settle", firstIdle.im, now.im, now.im.Bounds())
	if o.tt.FramePending() {
		o.fail(label+" keeps requesting frames", now.im.Bounds(), settled.im, now.im)
	}
}

func (o *visualOracle) body() ui.Rect {
	r, ok := o.tt.Find("Note body")
	if !ok {
		o.t.Fatal("missing editor")
	}
	return r
}

func (o *visualOracle) upper(at int) image.Rectangle {
	body := o.body()
	st := &o.app.page.state
	doc := st.Buffer.Snapshot()
	r := caretRect(o.t, st, doc.LineStart(doc.LineOf(at)))
	scale := zoomFactors[actualSizeIndex+o.app.zoomStep]
	top := int(math.Ceil(float64(body.Y)))
	bottom := max(top, int(body.Y+r.Y*scale))
	return image.Rect(int(math.Ceil(float64(body.X))), top, int(body.X+body.W), bottom)
}

func (o *visualOracle) roundTrip(label string, before visualFrame) {
	after := o.capture()
	if after.scroll != before.scroll {
		o.fail(fmt.Sprintf("%s: scroll %g -> %g", label, before.scroll, after.scroll), after.im.Rect, before.im, after.im)
	}
	o.identical(label, before.im, after.im, before.im.Bounds())
}

func (o *visualOracle) caretHeight(minH, maxH float32) {
	r, ok := o.tt.TextCaret()
	scale := zoomFactors[actualSizeIndex+o.app.zoomStep]
	if !ok || r.H/scale < minH || r.H/scale > maxH {
		o.fail(fmt.Sprintf("native caret %+v (active %t), want height %g..%g at zoom %g", r, ok, minH, maxH, scale), o.tt.Image().Bounds(), o.tt.Image())
	}
}

func (o *visualOracle) composition(at int, note string, steps []string) {
	st := &o.app.page.state
	st.Select(at, at)
	o.tt.Frame()
	line := st.Buffer.Pos(at).Line
	font := o.app.page.inputMethod.lineFont(line, st.LineStyles())
	want := font.Size * font.LineHeight
	o.caretHeight(want-2, want+2)
	upper := o.upper(at)
	before := o.capture()
	compose := func() {
		for _, s := range steps {
			o.tt.Compose(s, len([]rune(s)))
		}
	}
	o.trace("preedit", upper, compose)
	if st.Buffer.String() != note[:at]+steps[len(steps)-1]+note[at:] {
		o.t.Fatal("preedit did not reach the insertion point")
	}
	o.trace("cancel", upper, func() { o.tt.Compose("", 0) })
	if st.Buffer.String() != note || st.Cursor() != at {
		o.t.Fatal("cancel changed the text or insertion point")
	}
	o.roundTrip("cancel", before)
	o.trace("type", upper, func() { o.tt.Type("x") })
	if st.Buffer.String() != note[:at]+"x"+note[at:] {
		o.t.Fatal("typing did not insert exactly one character")
	}
	typed := o.capture()
	o.trace("continue typing", upper, func() { o.tt.Type("y") })
	o.trace("delete second character", upper, func() { o.tt.Key(0, ui.KeyBackspace) })
	o.roundTrip("delete second character", typed)
	o.trace("backspace", upper, func() { o.tt.Key(0, ui.KeyBackspace) })
	o.roundTrip("backspace", before)
	// Accepting one candidate can legitimately remove several rows of
	// preedit. Trace the growing and shrinking operations independently.
	o.trace("compose candidate", upper, compose)
	o.trace("commit", upper, func() { o.tt.Type("建") })
	if o.app.page.inputMethod.marked != nil || !strings.Contains(st.Buffer.String(), "建") {
		o.t.Fatal("candidate was not committed")
	}
}

func TestVisualAuditMatrix(t *testing.T) {
	// Cover every width/zoom pair. Rotate block, inline mark and insertion
	// site independently without taking the Cartesian product of renders.
	for i, tc := range []struct{ name, block string }{
		{"paragraph", "@plain text"}, {"quote", "> calm @**bold** water"},
		{"unordered", "- quiet *italics* @here"}, {"ordered", "12. @numbered <u>under</u>"},
		{"nested", "- parent\n  - child\n    - deep ~~crossed~~ @item"},
		{"task", "- [ ] @listen to `code`"}, {"quoted-list", "> - lamp `code` @here"},
		{"fence", "```go\n@hello()\n```"}, {"heading", "## bold @heading"},
		{"blank", "\n@\n> after blank"}, {"after-fence", "```\ncode\n```\n@\nnext"},
	} {
		for rotation := range 2 {
			width := []int{420, 680, 960}[(i+rotation)%3]
			zoom := []int{-1, 0, 2}[(i/3+i+2*rotation)%3]
			t.Run(fmt.Sprintf("%s/%d/zoom%d", tc.name, width, zoom), func(t *testing.T) {
				marked := "> Above\n\n" + tc.block + "\n\nBelow `code`"
				at := strings.IndexByte(marked, '@')
				note := strings.Replace(marked, "@", "", 1)
				o := newVisualOracle(t, note, width, 520, zoom)
				o.composition(at, note, []string{"j", "ji", "jia", "jian", "建安"})
			})
		}
	}
}

func TestVisualAuditWrapBoundary(t *testing.T) {
	for _, prefix := range []string{"> ", "- [ ] "} {
		note := "Above\n\n" + prefix + strings.Repeat("river bank ", 12) + "\n\nBelow"
		o := newVisualOracle(t, note, 420, 620, 0)
		st := &o.app.page.state
		start := len("Above\n\n" + prefix)
		y := caretRect(t, st, start).Y
		at := start
		for ; at < strings.Index(note, "\n\nBelow"); at++ {
			if caretRect(t, st, at).Y > y {
				break
			}
		}
		if caretRect(t, st, at).Y <= y {
			t.Fatal("fixture did not wrap")
		}
		o.composition(at, note, []string{"j", "ji", "jia", "jian", strings.Repeat("江岸", 16)})
	}
}

func TestVisualAuditScrollAndSidebars(t *testing.T) {
	blocks := strings.Repeat("> Upstream\n\n```\nferry()\n```\n\n- Bank\n\n", 8)
	note := blocks + "## Middle\n\nWriting here\n\n" + blocks
	at := strings.Index(note, "here")
	o := newVisualOracle(t, note, 960, 610, 0)
	st := &o.app.page.state
	st.Select(at, at)
	o.tt.Frame()
	body := o.body()
	beforeWheel := st.ScrollY()
	o.trace("scroll", image.Rectangle{}, func() { o.tt.Scroll(body.X+50, body.Y+50, 0, 70) })
	if st.ScrollY() == beforeWheel {
		t.Fatal("wheel did not move the viewport")
	}
	st.SetScrollY(st.LineTop(st.Buffer.Pos(at).Line) - st.ViewportHeight()/2)
	o.tt.Frame()
	first, last := st.VisibleLines()
	if first <= 0 || last >= st.Buffer.LineCount()-1 {
		t.Fatal("expected a mid-document viewport")
	}
	o.composition(at, note, []string{"j", "ji", "jia", "jian"})
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
		key  ui.Key
		open *bool
	}{
		{"outline", commandKey() | ui.Shift, ui.KeyO, &o.app.sidebarOpen},
		{"stream", commandKey(), ui.KeyBackslash, &o.app.collabOpen},
	} {
		before := o.capture()
		toggle := func() { o.tt.Key(tc.mods, tc.key) }
		o.trace("open "+tc.name, image.Rectangle{}, toggle)
		if !*tc.open {
			t.Fatal(tc.name + " did not open")
		}
		o.trace("close "+tc.name, image.Rectangle{}, toggle)
		if *tc.open {
			t.Fatal(tc.name + " did not close")
		}
		o.roundTrip(tc.name, before)
	}
}

func TestVisualAuditTableCaret(t *testing.T) {
	o := newVisualOracle(t, "Above\n\n| Head |\n| --- |\n| Cell |", 420, 420, 2)
	if err := o.tt.Click("Cell"); err != nil {
		t.Fatal(err)
	}
	o.caretHeight(tableSize-2, tableSize*tableLeading+2)
}

// The control frame has identical source, projection and selection, with just
// the paint under test switched off. It supplies independent glyph ink, so a
// long underline cannot count as its own supporting glyphs. Fixtures have no
// internal whitespace. Allow glyph side bearings and raster rounding; a
// compact code widget also has explicit padding on each side.
func (o *visualOracle) inkBound(before, painted *image.RGBA, start, end int, minRows, bearing int) {
	p := o.app.page
	body := o.body()
	text := p.state.Buffer.Snapshot()
	line := text.LineOf(start)
	row := caretRect(o.t, &p.state, text.LineStart(line))
	rects := p.inputMethod.lineSelectionRects(line, start, end)
	if len(rects) < minRows {
		o.fail(fmt.Sprintf("decoration has %d rows, want >=%d", len(rects), minRows), painted.Rect, before, painted)
	}
	var bands []image.Rectangle
	for _, r := range rects {
		x, y := body.X+readingColumnLeft+r.X, body.Y+row.Y+r.Y
		band := image.Rect(int(x), int(y), int(math.Ceil(float64(x+r.W))), int(math.Ceil(float64(y+r.H))))
		if r.X < 0 || r.W <= 0 || r.X+r.W > readingColumnWidth(body.W)+0.5 || !band.In(painted.Rect) {
			o.fail(fmt.Sprintf("selection rectangle %+v outside column %.1f", r, readingColumnWidth(body.W)), band, before, painted)
		}
		for xx := band.Min.X; xx < band.Max.X; xx++ {
			if darkInk(before, image.Rect(xx-bearing, band.Min.Y, xx+bearing+1, band.Max.Y)).Empty() {
				o.fail(fmt.Sprintf("decoration geometry crosses empty space at x=%d", xx), band, before, painted)
			}
		}
		bands = append(bands, band)
	}
	// Classify all changed pixels, including those outside the returned rects.
	// Horizontal lines can antialias one pixel beyond their endpoints.
	columns := make([][]bool, len(bands))
	for i, b := range bands {
		columns[i] = make([]bool, b.Dx())
	}
	for y := int(body.Y); y < int(body.Y+body.H); y++ {
		for x := int(body.X); x < int(body.X+body.W); x++ {
			if before.RGBAAt(x, y) == painted.RGBAAt(x, y) {
				continue
			}
			found := false
			for i, b := range bands {
				if image.Pt(x, y).In(b.Inset(-1)) {
					if x >= b.Min.X && x < b.Max.X {
						columns[i][x-b.Min.X] = true
					}
					found = true
					break
				}
			}
			if !found {
				o.fail(fmt.Sprintf("paint outside text at (%d,%d), expected %v", x, y, bands), painted.Rect, before, painted)
			}
		}
	}
	for i, b := range bands {
		covered := 0
		for _, painted := range columns[i] {
			if painted {
				covered++
			}
		}
		if covered < max(1, b.Dx()/2) {
			o.fail("missing decoration on text row", b, before, painted)
		}
	}
}

func TestVisualAuditDecorationInk(t *testing.T) {
	const glyphs = "江岸水声"
	long := strings.Repeat(glyphs, 9)
	for _, tc := range []struct {
		name, prefix, left, right, text string
		rows                            int
	}{
		{"underline", "> ", "<u>", "</u>", long, 2},
		{"paragraph-underline", "Written along the bank ", "<u>", "</u>", long, 2},
		{"heading-strike", "## River ", "~~", "~~", long, 2},
		{"preedit-fence-wrap", "```\n", "", "\n```", long, 2},
		{"strike", "- Parent\n  - ", "~~", "~~", long, 2},
		{"editable-code", "> ", "`", "`", long, 2},
		{"comment", "> ", "", "", long, 2},
		{"comment-fence", "```\n", "", "\n```", glyphs, 1},
		{"preedit-fence", "```\n", "", "\n```", glyphs, 1},
		{"preedit-wrap", "> ", "", "", long, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := "Above\n\n" + tc.prefix + tc.left
			start := len(prefix)
			content := tc.text
			if strings.HasPrefix(tc.name, "preedit") {
				content = ""
			}
			note := prefix + content + tc.right + "\n\nBelow"
			var a *App
			var tt *ui.Tester
			var events *collab.Store
			if strings.HasPrefix(tc.name, "comment") {
				a, tt, events = collaborationTest(t, note, true)
			} else {
				a, tt = writingTest(t, note)
			}
			o := &visualOracle{t: t, app: a, tt: tt}
			tt.SetSize(420, 560)
			p := a.page
			at := len(note)
			if strings.HasPrefix(tc.name, "preedit") {
				at = start
			}
			if tc.name == "editable-code" {
				at = start + len("江")
			}
			p.state.Select(at, at)
			tt.Frame()
			var before, painted *image.RGBA
			switch tc.name {
			case "comment", "comment-fence":
				before = tt.Image()
				_, err := events.Append(a.current, collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Quote: tc.text, Body: "Check"}))
				if err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				painted = tt.Image()
			case "preedit-fence", "preedit-fence-wrap", "preedit-wrap":
				tt.Compose(tc.text, len([]rune(tc.text)))
				painted = tt.Image()
				tt.Type(tc.text)
				before = tt.Image()
			default:
				painted = tt.Image()
				p.decoration.marks = nil
				p.decoration.codeBackgrounds = nil
				tt.Frame()
				before = tt.Image()
			}
			o.inkBound(before, painted, start, start+len(tc.text), tc.rows, 5)
			if tc.rows > 1 {
				// A native text service hitting the last painted glyph must get
				// its source index, including on a centered or indented continuation.
				at := start + len(tc.text) - len("声")
				cr := caretRect(t, &p.state, at)
				got, ok := p.inputMethod.IndexForPoint(ui.Point{X: cr.X, Y: cr.Y + cr.H/2})
				if want := p.inputMethod.units(at, at).Start; !ok || got != want {
					o.fail(fmt.Sprintf("text hit at %+v returned %d, want %d", cr, got, want), painted.Rect, before, painted)
				}
			}
		})
	}
}

func TestVisualAuditCancelAfterCaretReveal(t *testing.T) {
	note := strings.Repeat("> Upstream quote\n\n", 12) + "Writing here\n\n" + strings.Repeat("- Next\n\n", 15)
	o := newVisualOracle(t, note, 420, 410, 0)
	st := &o.app.page.state
	at := strings.Index(note, "here")
	st.Select(at, at)
	o.tt.Frame()
	st.SetScrollY(st.LineTop(st.Buffer.Pos(at).Line) - st.ViewportHeight()/2)
	o.tt.Frame()
	before := o.capture()
	s := strings.Repeat("江岸", 110)
	o.tt.Compose(s, len([]rune(s)))
	if st.ScrollY() == before.scroll {
		t.Fatal("long preedit did not reveal its final row")
	}
	o.tt.Compose("", 0)
	o.roundTrip("cancel after preedit reveal", before)
}

func TestVisualAuditCompactCodePill(t *testing.T) {
	const note = "Above\n\n- `Riverbank`\n\nBelow"
	a, tt := writingTest(t, note)
	p := a.page
	p.state.Select(len(note), len(note))
	tt.Frame()
	if len(p.decoration.codePills) != 1 {
		t.Fatal("expected a rendered code widget")
	}
	pill := p.decoration.codePills[0]
	o := &visualOracle{t: t, app: a, tt: tt}
	painted := tt.Image()
	// Render the same widget without its fill. Matching pixels by color also
	// erases antialiased text and list markers when the palette is neutral.
	marks := p.state.Replacements()
	for i, mark := range marks {
		if mark.Start == pill.start && mark.End == pill.end && mark.Content != nil {
			marks[i].Content = func(c *ui.Context, e ui.Element, r editor.Replacement) {
				original := c.Theme()
				control := *original
				control.SurfaceHover = control.Background
				c.SetTheme(&control)
				defer c.SetTheme(original)
				mark.Content(c, e, r)
			}
		}
	}
	p.state.SetReplacements(marks)
	tt.Frame()
	control := tt.Image()
	o.inkBound(control, painted, pill.start, pill.end, 1, inlineCodePad+3)
}

func TestVisualOracleRecognizesTransientFrames(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 40, 12))
	flash := image.NewRGBA(base.Rect)
	for x := 4; x < 12; x++ {
		flash.SetRGBA(x, 5, color.RGBA{150, 150, 150, 255})
	}
	a, b := visualFrame{im: base}, visualFrame{im: flash}
	for _, frames := range [][]visualFrame{{a, b, a}, {a, b, b, a}} {
		if !image.Pt(4, 5).In(revertedTile(frames)) {
			t.Fatal("missed a transient stroke")
		}
	}
	if r := revertedTile([]visualFrame{a, b, b}); !r.Empty() {
		t.Fatalf("persistent change reported at %v", r)
	}
	b.caret = ui.Rect{Y: 4, H: 3}
	if r := revertedTile([]visualFrame{a, b, a}); !r.Empty() {
		t.Fatalf("active caret row reported at %v", r)
	}
}

// Small independent axes keep every generated example valid Markdown and
// bound the cost of shrinking a failure with go test -fuzz=FuzzVisualAudit.
func FuzzVisualAudit(f *testing.F) {
	f.Add(uint8(1), uint8(2), uint8(0), uint8(2), false)
	f.Add(uint8(3), uint8(1), uint8(1), uint8(1), true)
	f.Fuzz(func(t *testing.T, block, mark, width, zoom uint8, middle bool) {
		prefixes := []string{"", "> ", "- ", "- parent\n  1. ", "> - [ ] ", "## "}
		marks := [][2]string{{"", ""}, {"**", "**"}, {"<u>", "</u>"}, {"~~", "~~"}, {"`", "`"}, {"*", "*"}}
		pair := marks[int(mark)%len(marks)]
		prefix := "Above\n\n" + prefixes[int(block)%len(prefixes)] + pair[0]
		at := len(prefix)
		if middle {
			at += len("River")
		}
		note := prefix + "Riverbank" + pair[1] + "\n\nBelow"
		o := newVisualOracle(t, note, []int{420, 680, 960}[width%3], 500, []int{-1, 0, 2}[zoom%3])
		o.composition(at, note, []string{"j", "ji", "jia", "jian", "江岸"})
	})
}

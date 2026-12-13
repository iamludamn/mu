package ui

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

const (
	tableSize    = 14
	tableLeading = 22.0 / tableSize
	tablePadY    = 8
)

type tableLayout struct {
	source string
	widths []float32
}

type tableCell struct {
	start, end int
	label      string
	spans      []ui.Span
	width      float32
}

type tableRow struct {
	line  int
	font  ui.Font
	cells []tableCell
}

func (t *typesetter) table(i int) int {
	block := t.doc.Block(i)
	align := block.Align
	if len(align) == 0 {
		return t.text.LineOf(block.End)
	}
	width := readingColumnWidth(t.key.width)
	room := max(1, width-1) // The row owns the left rule; each cell owns its right rule.
	padX := min(12, room/float32(len(align))/6)
	inset := 2*padX + 1
	widths := make([]float32, len(align))
	var rows []tableRow
	// GFM accepts bare text as a one-cell row. Keep trailing lines without
	// a pipe in the prose layout so typing below a table leaves its end fixed.
	lastRow := i + 1
	for r := range t.doc.Children(i) {
		if strings.Contains(t.text.Line(t.text.LineOf(t.doc.Block(r).Start)), "|") {
			lastRow = r
		}
	}
	for r := range t.doc.Children(i) {
		if r > lastRow {
			break
		}
		b := t.doc.Block(r)
		row := tableRow{line: t.text.LineOf(b.Start), font: ui.Font{
			Family: theme.TableFont, Size: tableSize, Weight: 400, LineHeight: tableLeading,
		}}
		if b.Header {
			row.font.Weight = 700
		}
		for j := range t.doc.Children(r) {
			in := t.doc.Inlines(j)
			face := ui.Span{Color: t.scheme.UI.Text, Font: row.font.Family, Size: row.font.Size, Weight: row.font.Weight}
			spans := tableSpans(nil, in, 0, len(in), face)
			// An unconstrained layout still breaks at explicit newlines.
			w, _ := ui.ShapeRichText(spans, row.font, 0).Size()
			col := len(row.cells)
			widths[col] = max(widths[col], float32(math.Ceil(float64(w))))
			row.cells = append(row.cells, tableCell{start: t.doc.Block(j).Start, end: t.doc.Block(j).End, label: inlineText(in), spans: spans, width: w})
		}
		rows = append(rows, row)
	}
	// Fit the original content widths to the current viewport. Editing a
	// cell should wrap its text without moving every adjacent column.
	header := rows[0].line
	source := t.doc.Source()[block.Start:block.End]
	previous := t.page.tableLayouts[header]
	field := t.page.cell
	if len(previous.widths) == len(widths) && (previous.source == source || field != nil && field.header == header) {
		copy(widths, previous.widths)
	}
	if t.tableLayouts == nil {
		t.tableLayouts = make(map[int]tableLayout)
	}
	t.tableLayouts[header] = tableLayout{source, slices.Clone(widths)}
	for j := range widths {
		widths[j] += inset
	}
	fitTableColumns(widths, room, inset)
	// Snap shared column boundaries cumulatively so fractional widths do not
	// spread a vertical rule over two pixels at the default zoom.
	var edge, snapped float32
	for j, w := range widths {
		edge += w
		next := float32(math.Round(float64(edge)))
		if j == len(widths)-1 {
			next = room
		}
		widths[j], snapped = next-snapped, next
	}
	rule := t.scheme.UI.Border
	p := t.page
	// A note can open with its caret at the very start of a table.
	// Keep that first row clickable, while retaining source editing when
	// the body caret is moved into a Markdown row with the keyboard.
	sourceRow := func(line int) bool {
		return p.cell == nil && t.editingLine(line) &&
			(!t.key.caret.Empty() || t.key.caret.Head != t.text.LineStart(line))
	}
	for n, row := range rows {
		if sourceRow(row.line) {
			continue
		}
		var top float32
		if n == 0 || sourceRow(rows[n-1].line) || sourceRow(row.line-1) {
			top = 1
		}
		textHeight := float32(tableSize * tableLeading)
		for j, cell := range row.cells {
			w := max(1, float32(math.Floor(float64(widths[j]-inset))))
			if len(cell.spans) > 0 {
				_, h := ui.ShapeRichText(cell.spans, row.font, w).Size()
				textHeight = max(textHeight, h)
			}
			if field := p.cell; field != nil && field.cellPosition == (cellPosition{rows[0].line, n, j}) {
				_, h := ui.ShapeRichText([]ui.Span{{Text: field.text}}, row.font, w).Size()
				textHeight = max(textHeight, h)
			}
		}
		height := max(t.key.taskTarget, float32(math.Ceil(float64(textHeight)))+2*tablePadY+1+top)
		t.lines = append(t.lines, editor.LineStyle{Line: row.line, LineHeight: height / theme.BodySize})
		t.marks = append(t.marks, editor.Replacement{
			Start: t.text.LineStart(row.line), End: t.text.LineEnd(row.line), Width: width, Interactive: true,
			Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
				e.Row().Role(ui.RoleRow).AlignItems(ui.Stretch).BorderWidth(top, 0, 1, 1).BorderColor(rule).Children(func() {
					for j, cell := range row.cells {
						pos := cellPosition{rows[0].line, n, j}
						if field := p.cell; field != nil && field.cellPosition == pos {
							in := ui.TextAreaBase(c.Key(j), &field.text).Label("Edit table cell").
								Width(widths[j]).MinWidth(0).FillHeight().
								Padding(tablePadY-1, padX, tablePadY-1, max(0, padX-1)).
								Scrollbars(false).
								Font(row.font.Family).FontSize(tableSize).FontWeight(row.font.Weight).
								LineHeight(tableLeading).Border(1, c.Theme().Focus)
							if field.cancelIME {
								// Transitioning InputMethod off asks AppKit to discard
								// its marked input context as well as the widget preedit.
								in.InputMethod(false)
								field.cancelIME = false
								c.Invalidate()
							}
							in.ObserveInput(func(ev ui.InputEvent) {
								switch ev.Kind {
								case ui.InputCompose:
									field.composeSeen = ev.Text != ""
									if field.composeSeen && p.onKeySound != nil {
										p.onKeySound(keyNormal)
									}
								case ui.InputKeyUp:
									// AppKit delivers marked text directly to the native
									// widget client and withholds composing keydowns.
									if runtime.GOOS == "darwin" && (ev.Mods == 0 || ev.Mods == ui.Shift) {
										field.composeKeyUp = ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ || ev.Key == ui.KeyBackspace
									}
								case ui.InputText:
									field.silentChange = false
									field.skipSpacing = false
								case ui.InputCommand:
									field.pasteLiteral = ev.Text == "pasteAndMatchStyle"
									field.skipSpacing = true
								case ui.InputKeyDown:
									field.pasteLiteral = false
									field.silentChange = ev.Mods&(ui.Cmd|ui.Ctrl) != 0
									field.skipSpacing = field.silentChange || ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete
								}
							}).
								OnPaste(func(clipboard string) bool {
									field.skipSpacing = true
									dest, ok := linkDestination(clipboard)
									if !ok || field.pasteLiteral {
										return false
									}
									field.paste, field.pasteDest = clipboard, dest
									return true
								}).
								OnChange(func() {
									if !in.Composing() && field.saved != field.text {
										anchor, caret := in.TextAnchorCaret()
										if !field.skipSpacing && anchor == caret {
											field.spaceCommit(caret)
											if field.spacingCaret != 0 {
												c.Invalidate()
											}
										}
										p.writeCell(field, field.text)
										if p.onKeySound != nil && !field.silentChange {
											p.onKeySound(keyNormal)
										}
									}
									field.silentChange = false
									field.skipSpacing = false
								}).
								OnTextKey(func(k ui.TextKey) bool {
									if (field.composing || field.composeSeen) && k.Mods != 0 &&
										(k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) {
										k.SetText(field.saved)
										field.composing, field.composeSeen = false, false
										field.cancelIME = runtime.GOOS == "darwin"
										return true
									}
									if p.onKeySound != nil && (k.Mods == 0 || k.Mods == ui.Shift) {
										switch k.Key {
										case ui.KeyEnter:
											field.silentChange = k.Mods == ui.Shift
											p.onKeySound(keyEnter)
										case ui.KeyTab, ui.KeySpace:
											p.onKeySound(keySpace)
										case ui.KeyBackspace, ui.KeyDelete:
											field.silentChange = true
											p.onKeySound(keyBackspace)
										}
									}
									return p.cellKey(field, k)
								}).
								ContextMenu(func(m *ui.Menu) {
									p.tableMenu(m, pos, len(align))
									m.Separator()
									m.EditItems()
								})
							field.composing = in.Composing()
							if field.spacingCaret != 0 {
								in.SetTextSelection(field.spacingCaret, field.spacingCaret)
								field.spacingCaret = 0
							}
							if field.composeKeyUp && field.composing && !field.composeSeen && p.onKeySound != nil {
								p.onKeySound(keyNormal)
							}
							field.composeKeyUp = false
							p.applyCellPaste(field, in)
							p.applyCellStyles(field, in)
							if field.focus {
								in.Focus().SetTextSelection(field.focusCaret, field.focusCaret)
								field.focus = false
							}
							continue
						}
						label := cell.label
						if label == "" {
							label = fmt.Sprintf("Row %d, column %d", n+1, j+1)
						}
						btn := ui.ButtonBase(c).KeepFocus().Column().AlignItems(ui.Stretch).Justify(ui.Start).
							Width(widths[j]).MinWidth(0).Padding(tablePadY, padX).BorderWidth(0, 1, 0, 0).BorderColor(rule).
							Clip().Role(ui.RoleCell).Label(label).Cursor(ui.CursorText)
						if time.Now().Before(p.commentPulseUntil) && cell.start < p.commentPulseByte+len(p.commentPulse) && cell.end > p.commentPulseByte {
							btn.Background(commentHighlightColor)
						}
						if n == 0 {
							btn.Role(ui.RoleColumnHeader)
						}
						x, y, over := btn.PointerPosition()
						btn.ContextMenu(func(m *ui.Menu) { p.tableMenu(m, pos, len(align)) }).Children(func() {
							s := ui.RichText(c, cell.spans...).Font(row.font.Family).FontSize(row.font.Size).
								FontWeight(row.font.Weight).LineHeight(tableLeading).FillWidth()
							switch align[j] {
							case parser.AlignCenter:
								s.TextAlign(ui.Center)
							case parser.AlignRight:
								s.TextAlign(ui.End)
							}
						}).OnClick(func() {
							p.editCell(pos)
							if over && p.cell != nil && p.cell.cellPosition == pos {
								textAlign := ui.Start
								switch align[j] {
								case parser.AlignCenter:
									textAlign = ui.Center
								case parser.AlignRight:
									textAlign = ui.End
								}
								shape := ui.TextShape{Width: max(1, widths[j]-inset), Align: textAlign}
								layout := ui.ShapeRichTextWith(cell.spans, row.font, shape)
								units := layout.IndexAt(ui.Point{X: x - padX, Y: y - tablePadY})
								if units >= ui.UTF16Len(cell.label) && cell.label != "" {
									p.cell.focusCaret = utf8.RuneCountInString(p.cell.text)
								} else {
									p.cell.focusCaret = utf8.RuneCountInString(cell.label[:ui.UTF16ByteOffset(cell.label, units)])
								}
							}
						})
					}
				})
			},
		})
	}
	separator := rows[0].line + 1
	t.foldLine(separator)
	return max(separator, rows[len(rows)-1].line)
}

// Expand columns proportionally when they all fit. Otherwise leave short
// columns at their natural width and distribute the rest among the long ones.
func fitTableColumns(widths []float32, room, inset float32) {
	share := room / float32(len(widths))
	minWidth := min(share, inset+2*tableSize)
	var total, reserved float32
	for i, w := range widths {
		widths[i] = max(minWidth, min(w, room))
		total += widths[i]
		reserved += min(widths[i], share)
	}
	if total <= room {
		for i := range widths {
			widths[i] *= room / total
		}
		return
	}
	var scale float32
	if room > reserved {
		scale = (room - reserved) / (total - reserved)
	}
	for i, w := range widths {
		base := min(w, share)
		widths[i] = base + (w-base)*scale
	}
}

func tableSpans(out []ui.Span, in []parser.Inline, start, end int, face ui.Span) []ui.Span {
	for i := start; i < end; i = in[i].Next {
		node := in[i]
		run := face
		switch node.Kind {
		case parser.Strong:
			run.Weight = 700
		case parser.Emphasis:
			run.Italic = true
		case parser.Strikethrough:
			run.Strikethrough = true
		case parser.Link:
			run.Underline = true
		case parser.Code:
			run.Size = face.Size * .875
			run.Background = face.Color.Alpha(.07)
			run.Radius = 3
			run.Font = theme.Mono
			run.Text = node.Text
		case parser.Text, parser.Math, parser.Reference, parser.Mention:
			run.Text = node.Text
		case parser.SoftBreak:
			run.Text = " "
		case parser.LineBreak:
			run.Text = "\n"
		case parser.HTML:
			if cellBreak(node.Text) {
				run.Text = "\n"
			}
		}
		if node.Next > i+1 {
			out = tableSpans(out, in, i+1, node.Next, run)
		} else if run.Text != "" {
			out = append(out, run)
		}
	}
	return out
}

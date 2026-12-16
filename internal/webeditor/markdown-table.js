import { EditorSelection, Prec, StateEffect, StateField } from '@codemirror/state'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, keymap, showTooltip, WidgetType } from '@codemirror/view'

function containing(state, pos, name) {
  for (let node = syntaxTree(state).resolveInner(pos, -1); node; node = node.parent) {
    if (node.name === name) return node
  }
  return null
}

// Keep the offsets in the source, including when a cell contains an escaped pipe.
function fields(text, base) {
  const edges = []
  let escaped = false
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '|' && !escaped) edges.push(i)
    escaped = !escaped && text[i] === '\\'
  }
  if (!edges.length || text.slice(0, edges[0]).trim()) edges.unshift(-1)
  if (text.slice(edges.at(-1) + 1).trim()) edges.push(text.length)
  const cells = []
  for (let i = 1; i < edges.length; i++) {
    const from = edges[i - 1] + 1,
      to = edges[i]
    const raw = text.slice(from, to),
      value = raw.trim()
    const start = value ? from + raw.indexOf(value) : from + Math.min(raw.length, 1)
    cells.push({
      from: from + base,
      to: to + base,
      start: start + base,
      end: start + base + value.length,
      value,
    })
  }
  return cells
}

function grid(state, table) {
  const doc = state.doc,
    first = doc.lineAt(table.from).number,
    last = doc.lineAt(table.to).number
  const rows = [],
    widths = []
  const rowStarts = new Map(
    table.getChildren('TableRow').map((row) => [doc.lineAt(row.from).number, row.from]),
  )
  for (let n = first; n <= last; n++) {
    const line = doc.line(n)
    const start =
      n === first
        ? table.from
        : (rowStarts.get(n) ?? line.from + (line.text.match(/^(?:\s*>\s*)*/)?.[0].length ?? 0))
    const cells = fields(doc.sliceString(start, line.to), start)
    rows.push({ line, start, cells })
    if (n === first + 1) continue
    for (let c = 0; c < cells.length; c++) {
      const size = [...cells[c].value].reduce((len, ch) => len + (ch.codePointAt(0) >= 0x2e80 ? 2 : 1), 0)
      widths[c] = Math.min(32, Math.max(widths[c] ?? 6, size + 2))
    }
  }
  return { rows, widths }
}

function selectedCell(view) {
  const { state } = view,
    pos = state.selection.main.head
  const table = containing(state, pos, 'Table')
  if (!table) return null
  const data = grid(state, table)
  const i = data.rows.findIndex((row) => row.line.from <= pos && row.line.to >= pos)
  if (i < 0 || i === 1) return null
  const j = data.rows[i].cells.findIndex((cell) => pos >= cell.from && pos <= cell.to)
  return j < 0 ? null : { ...data, i, j }
}

function tableKey(view, key) {
  if (view.composing) return false
  const active = selectedCell(view)
  if (!active) return false
  let { rows, widths, i, j } = active
  if (key === 'Escape') {
    const end = rows.at(-1).line.to
    const eof = end === view.state.doc.length
    view.dispatch({
      changes: eof ? { from: end, insert: '\n' } : undefined,
      selection: { anchor: end + 1 },
      scrollIntoView: true,
    })
    return true
  }
  if (key === 'Enter') i++
  else if (key === 'Tab') {
    if (++j >= widths.length) {
      i++
      j = 0
    }
  } else if (--j < 0) {
    i--
    j = widths.length - 1
  }
  if (i === 1) i += key === 'Shift-Tab' ? -1 : 1
  if (i < 0) return true
  if (i >= rows.length) {
    const last = rows.at(-1),
      prefix = last.line.text.slice(0, last.start - last.line.from)
    const row = '|' + '  |'.repeat(widths.length)
    view.dispatch({
      changes: { from: last.line.to, insert: '\n' + prefix + row },
      selection: { anchor: last.line.to + 1 + prefix.length + 2 + 3 * j },
      userEvent: 'input',
      scrollIntoView: true,
    })
  } else {
    const cell = rows[i].cells[Math.min(j, rows[i].cells.length - 1)]
    if (!cell) return false
    view.dispatch({ selection: { anchor: cell.start, head: cell.end }, scrollIntoView: true })
  }
  return true
}

// Reuse the Markdown tree for presentation in cells. Only text and known inline
// elements are emitted; notes can never insert HTML into the application.
function richCell(state, node, base) {
  if (!node) return []
  const runs = []
  function visit(n, classes = '') {
    const raw = state.sliceDoc(n.from, n.to)
    if (/^(?:EmphasisMark|StrikethroughMark|CodeMark|LinkMark|URL|LinkTitle)$/.test(n.name)) return
    if (n.name === 'HTMLTag') {
      if (/^<br\s*\/?\s*>$/i.test(raw)) runs.push({text:'\n', classes, offset:n.from - base, breakEnd:n.to - base})
      return
    }
    if (n.name === 'Escape') { runs.push({text:raw.slice(1), classes, offset:n.from + 1 - base}); return }
    const add = {StrongEmphasis:'mu-md-strong', Emphasis:'mu-md-em', Strikethrough:'mu-md-strike',
      InlineCode:'mu-md-inline-code', Link:'mu-md-under'}[n.name]
    if (add) classes = (classes + ' ' + add).trim()
    let at = n.from
    for (let child = n.firstChild; child; child = child.nextSibling) {
      if (child.from > at) runs.push({text:state.sliceDoc(at, child.from), classes, offset:at - base})
      visit(child, classes)
      at = child.to
    }
    if (at < n.to) runs.push({text:state.sliceDoc(at, n.to), classes, offset:at - base})
  }
  visit(node)
  return runs
}

// Short columns retain their natural widths when long ones must wrap.
function fitColumns(widths, room, padding) {
  const equal = room / widths.length, minimum = Math.min(equal, padding + 28)
  const natural = widths.map(w => Math.max(minimum, Math.min(w + padding, room)))
  const total = natural.reduce((a,b) => a+b, 0)
  let sizes
  if (total <= room) sizes = natural.map(w => w * room / total)
  else {
    const reserved = natural.reduce((a,w) => a + Math.min(w, equal), 0)
    const scale = total > reserved ? (room - reserved) / (total - reserved) : 0
    sizes = natural.map(w => Math.min(w, equal) + Math.max(0, w-equal) * scale)
  }
  let edge = 0, rounded = 0
  return sizes.map((w, i) => {
    edge += w
    const next = i === sizes.length - 1 ? room : Math.round(edge)
    const percent = 100 * (next - rounded) / room
    rounded = next
    return percent
  })
}

// Widget DOM isn't editable. Keep offsets relative to the cell so CodeMirror
// can reuse it when text earlier in the document changes.
const cellRuns = new WeakMap()

export function cellTextOffset(view, text) {
  const run = cellRuns.get(text)
  return run ? view.posAtDOM(text.parentElement.closest('.mu-table-cell')) + run.offset : view.posAtDOM(text)
}

function cellHit(view, event) {
  const doc = view.dom.ownerDocument
  const x = event.clientX, y = event.clientY
  const cell = doc.elementFromPoint(x, y)?.closest('.mu-table-cell')
  if (!cell || !view.contentDOM.contains(cell)) return null
  const caret = doc.caretPositionFromPoint?.(x, y) ?? doc.caretRangeFromPoint?.(x, y)
  const text = caret?.offsetNode ?? caret?.startContainer
  const offset = caret?.offset ?? caret?.startOffset
  const base = view.posAtDOM(cell)
  if (text?.nodeType === 3 && cell.contains(text)) {
    const run = cellRuns.get(text)
    if (run?.breakEnd && offset) return base + run.breakEnd
    if (run || cell.classList.contains('mu-cell-editing')) return cellTextOffset(view, text) + offset
  }
  const line = view.state.doc.lineAt(base)
  const field = fields(line.text, line.from).find(c => c.from === base)
  const box = cell.getBoundingClientRect()
  return field ? (x < box.left + box.width / 2 ? field.start : field.end) : base
}

const cellSelection = EditorView.mouseSelectionStyle.of((view, event) => {
  if (event.button !== 0 || !event.target.closest?.('.mu-table-cell')) return null
  let start = cellHit(view, event)
  if (start == null) return null
  // Native drag-and-drop treats a partially selected widget as a whole cell.
  event.preventDefault()
  let original = view.state.selection
  // Keep the formatted widget under the pointer until we know this is a
  // click. Revealing Markdown on mouse-down moves the text during a drag.
  let pending = !event.shiftKey && event.detail < 2 && !event.target.closest('.mu-cell-editing')
  if (pending) view.dom.ownerDocument.addEventListener('mouseup', () => {
    if (pending && view.dom.isConnected && view.state.selection.eq(original)) {
      view.dispatch({selection: EditorSelection.cursor(start), userEvent:'select.pointer'})
    }
  }, {once:true})
  return {
    update(update) {
      if (update.docChanged) {
        start = update.changes.mapPos(start)
        original = original.map(update.changes)
      }
    },
    get(move, extend) {
      const head = move === event ? start : cellHit(view, move) ??
        view.posAtCoords({x:move.clientX, y:move.clientY}, false)
      if (pending && head === start) return original
      pending = false
      if (extend) return EditorSelection.single(original.main.anchor, head)
      if (event.detail === 2) {
        const a = view.state.wordAt(start), b = view.state.wordAt(head)
        if (a && b) return head < start ? EditorSelection.single(a.to, b.from) : EditorSelection.single(a.from, b.to)
      }
      return EditorSelection.single(start, head)
    },
  }
})

class Cell extends WidgetType {
  ignoreEvent(event) {
    return event.type !== 'contextmenu' && event.type !== 'mousedown'
  }
  constructor(runs, style, header) {
    super()
    Object.assign(this, { runs, style, header })
  }
  eq(other) {
    return this.style === other.style && this.header === other.header && this.runs.length === other.runs.length &&
      this.runs.every((run, i) => run.text === other.runs[i].text && run.classes === other.runs[i].classes &&
        run.offset === other.runs[i].offset && run.breakEnd === other.runs[i].breakEnd)
  }
  toDOM() {
    const span = document.createElement('span')
    span.className = 'mu-table-cell'
    span.style.cssText = this.style
    span.setAttribute('role', this.header ? 'columnheader' : 'cell')
    for (const run of this.runs) {
      const text = document.createTextNode(run.text)
      cellRuns.set(text, run)
      if (run.classes) {
        const mark = span.appendChild(document.createElement('span'))
        mark.className = run.classes
        mark.append(text)
      } else span.append(text)
    }
    if (!span.firstChild) span.textContent = '\u00a0'
    return span
  }
}

function measureTable(state, node, ctx, prior) {
  const {rows, widths} = grid(state, node)
  const align = rows[1].cells.map(c => /^:.*:$/.test(c.value) ? 'center' : /:$/.test(c.value) ? 'end' : 'start')
  const reuse = prior?.length === widths.length
  const measured = reuse ? prior : Array(widths.length).fill(0)
  const runs = new Map()
  const docRows = [node.getChild('TableHeader'), ...node.getChildren('TableRow')]
  for (let i = 0; i < docRows.length; i++) {
    const row = rows[i === 0 ? 0 : i + 1]
    if (!row || !docRows[i]) continue
    for (const cellNode of docRows[i].getChildren('TableCell')) {
      const j = row.cells.findIndex(c => c.from <= cellNode.from && c.to >= cellNode.to)
      if (j < 0) continue
      const content = richCell(state, cellNode, row.cells[j].from)
      runs.set(row.cells[j].from, content)
      if (!ctx || reuse) continue
      let lineWidth = 0
      for (const {text, classes} of content) {
        const mono = classes.includes('mu-md-inline-code')
        ctx.font = (classes.includes('mu-md-em') ? 'italic ' : '') + (classes.includes('mu-md-strong') ? '600 ' : i === 0 ? '700 ' : '400 ') +
          (mono ? '12.25px Menlo, monospace' : '14px "Mu Sans", "Mu Han", sans-serif')
        for (const [k, line] of text.split('\n').entries()) {
          if (k) { measured[j] = Math.max(measured[j], lineWidth); lineWidth = 0 }
          lineWidth += ctx.measureText(line).width
        }
      }
      measured[j] = Math.max(measured[j], Math.ceil(lineWidth))
    }
  }
  if (!ctx) return {rows, align, measured, runs}
  const spaces = [700, 400].map(weight => {
    ctx.font = weight + ' 14px "Mu Sans", "Mu Han", sans-serif'
    return ctx.measureText(' ').width
  })
  return {rows, align, measured, runs, spaces}
}

// The review uses the same formatted cells as the editor, without caret or
// selection handlers. Native table layout fits both columns as they resize.
export function reviewTable(state, node) {
  const {rows, align, runs, measured} = measureTable(state, node)
  const table = document.createElement('table')
  for (const [i, row] of rows.entries()) {
    if (i === 1) continue
    const tr = table.insertRow()
    for (let j = 0; j < measured.length; j++) {
      const cell = tr.insertCell()
      const content = runs.get(row.cells[j]?.from) || []
      cell.append(new Cell(content, '--mu-align:' + (align[j] || 'start'), i === 0).toDOM())
    }
  }
  return table
}

export function decorateTable(view, node, add, visibleFrom, visibleTo, cache) {
  if (cache.doc !== view.state.doc) { cache.doc = view.state.doc; cache.tables = new Map() }
  cache.context ??= view.dom.ownerDocument.createElement('canvas').getContext('2d')
  if (!cache.tables.has(node.from)) {
    const table = measureTable(view.state, node, cache.context, cache.widths.get(node.from))
    cache.widths.set(node.from, table.measured)
    cache.tables.set(node.from, table)
  }
  const {rows, align, measured, runs, spaces} = cache.tables.get(node.from)
  if (!measured.length) return
  const selection = view.state.selection.main
  const room = Math.max(1, view.contentDOM.clientWidth - 24)
  const pad = Math.min(12, room / measured.length / 6)
  const fractions = fitColumns(measured, room, 2 * pad)
  for (let i = 0; i < rows.length; i++) {
    const { line, start, cells } = rows[i]
    if (line.to < visibleFrom || line.from > visibleTo) continue
    const active = line.from <= selection.head && selection.head <= line.to
    add(
      Decoration.line({
        class: 'mu-table-row' + (i === 0 ? ' mu-table-head' : '') + (i === 1 ? ' mu-table-separator' : ''),
      }),
      line.from,
    )
    if (i === 1) continue
    let end = start
    for (let j = 0; j < cells.length; j++) {
      const cell = cells[j],
        style = '--mu-cell:' + fractions[j] + '%;--mu-table-pad:' + pad + 'px;--mu-align:' + (align[j] || 'start')
      if (cell.from > end) add(Decoration.mark({ class: 'mu-table-pipe' }), end, cell.from)
      const editing = active && selection.from >= cell.from && selection.to <= cell.to &&
        (selection.empty || (cache.editing >= cell.from && cache.editing <= cell.to))
      if (cell.to > cell.from) {
        let d
        if (editing) {
          // Keep the source spaces editable in the inset. Otherwise the
          // leading space shifts left-aligned text and the trailing space
          // shifts right-aligned text on entry.
          const space = spaces[i === 0 ? 0 : 1]
          const before = Math.min(pad, (cell.start - cell.from) * space)
          const after = align[j] === 'start' ? 0 : Math.min(pad, (cell.to - cell.end) * space)
          d = Decoration.mark({
            class: 'mu-table-cell mu-cell-editing',
            attributes: {style: style + ';text-indent:-' + before + 'px;padding-inline-end:' + (pad - after) + 'px'},
          })
        } else {
          d = Decoration.replace({ widget: new Cell(runs.get(cell.from) || [], style, i === 0) })
        }
        add(d, cell.from, cell.to)
      }
      end = cell.to
    }
    if (line.to > end) add(Decoration.mark({ class: 'mu-table-pipe' }), end, line.to)
  }
}

export function insertTable(view, rows = 2, cols = 2, range = view.state.selection.main) {
  const { doc } = view.state,
    before = doc.sliceString(Math.max(0, range.from - 2), range.from)
  const prefix = !before || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
  const row = '|' + '  |'.repeat(cols)
  const text = [row, '|' + ' --- |'.repeat(cols), ...Array(Math.max(0, rows - 1)).fill(row)].join('\n')
  const after = doc.sliceString(range.to, Math.min(doc.length, range.to + 2))
  const suffix = after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
  view.dispatch({
    changes: { from: range.from, to: range.to, insert: prefix + text + suffix },
    selection: { anchor: range.from + prefix.length + 2 },
    userEvent: 'input',
    scrollIntoView: true,
  })
  view.focus()
  return true
}

const chooseSize = StateEffect.define()
const slashMenu = StateField.define({
  create: () => null,
  update(value, tr) {
    for (const effect of tr.effects) if (effect.is(chooseSize)) return effect.value
    if (!(tr.docChanged || tr.selection)) return value
    const pos = tr.state.selection.main.head
    const before = tr.state.doc.lineAt(pos)
    const m = /(?:^|\s)(\/(?:[a-z]*|表格?))$/i.exec(before.text.slice(0, pos - before.from))
    if (!m || !['table', '表格'].some((s) => s.startsWith(m[1].slice(1).toLowerCase()))) return null
    if (!value && (!tr.isUserEvent('input.type') || m[1] !== '/')) return null
    if (
      containing(tr.state, pos, 'FencedCode') ||
      containing(tr.state, pos, 'InlineCode') ||
      containing(tr.state, pos, 'Table')
    )
      return null
    return { from: pos - m[1].length, to: pos, rows: value?.rows ?? 2, cols: value?.cols ?? 2 }
  },
  provide(field) {
    return showTooltip.from(field, (menu) =>
      !menu
        ? null
        : {
            pos: menu.from,
            above: false, offset: {x:0,y:6},
            create(view) {
              const dom = document.createElement('div')
              dom.className = 'mu-table-menu'
              dom.setAttribute('role', 'group')
              dom.setAttribute('aria-label', 'Insert table')
              const label = dom.appendChild(document.createElement('header'))
              label.append('Insert table')
              const size = label.appendChild(document.createElement('strong'))
              size.textContent = menu.rows + ' × ' + menu.cols
              const buttons = dom.appendChild(document.createElement('div'))
              buttons.className = 'mu-table-sizes'
              for (let r = 1; r <= 5; r++)
                for (let c = 1; c <= 5; c++) {
                  const button = buttons.appendChild(document.createElement('button'))
                  button.type = 'button'
                  button.setAttribute('aria-label', r + ' rows, ' + c + ' columns')
                  button.classList.toggle('selected', r <= menu.rows && c <= menu.cols)
                  button.onmouseenter = () => {
                    if (menu.rows === r && menu.cols === c) return
                    view.dispatch({effects: chooseSize.of({...menu, rows:r, cols:c})})
                  }
                  button.onmousedown = (e) => e.preventDefault()
                  button.onclick = () => insertTable(view, r, c, menu)
                }
              return { dom }
            },
          },
    )
  },
})

function slashKey(view, key) {
  const menu = view.state.field(slashMenu)
  if (!menu || view.composing) return false
  if (key === 'Enter') return insertTable(view, menu.rows, menu.cols, menu)
  let value = { ...menu }
  if (key === 'Escape') value = null
  else if (key === 'ArrowRight') value.cols = Math.min(5, value.cols + 1)
  else if (key === 'ArrowLeft') value.cols = Math.max(1, value.cols - 1)
  else if (key === 'ArrowDown') value.rows = Math.min(5, value.rows + 1)
  else if (key === 'ArrowUp') value.rows = Math.max(1, value.rows - 1)
  view.dispatch({ effects: chooseSize.of(value) })
  return true
}

export const tableCommands = [
  slashMenu,
  cellSelection,
  // A browser selection cannot end inside a replacement widget. Chromium
  // may report the input at a cell boundary instead of the selected source.
  EditorView.inputHandler.of((view, from, to, text) => {
    const {state} = view, range = state.selection.main
    if (range.empty || (range.from === from && range.to === to)) return false
    if (!containing(state, range.from, 'Table') && !containing(state, range.to, 'Table')) return false
    view.dispatch(state.replaceSelection(text), {
      userEvent: view.composing ? 'input.type.compose' : 'input.type',
      scrollIntoView: true,
    })
    return true
  }),
  Prec.highest(
    keymap.of([
      ...['Enter', 'Escape', 'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].map((key) => ({
        key,
        run: (view) => slashKey(view, key),
      })),
      ...['Enter', 'Tab', 'Shift-Tab', 'Escape'].map((key) => ({ key, run: (view) => tableKey(view, key) })),
    ]),
  ),
]

function editGrid(view, table, at, column, action) {
  const { rows, widths } = grid(view.state, table)
  const row = rows[at],
    last = rows.at(-1).line
  const prefix = view.state.sliceDoc(row.line.from, row.start)
  const changes = []
  if (action === 'insertRowAbove' || action === 'insertRowBelow') {
    const above = action === 'insertRowAbove' && at > 1
    const anchor = above ? row : at === 0 ? rows[1] : row
    const blank = prefix + '|' + '  |'.repeat(widths.length)
    changes.push(
      above
        ? { from: anchor.line.from, insert: blank + '\n' }
        : { from: anchor.line.to, insert: '\n' + blank },
    )
  } else if (action === 'deleteRow' && at !== 0) {
    changes.push({ from: row.line.from - 1, to: row.line.to })
  } else if (
    (action === 'deleteColumn' && widths.length === 1) ||
    (action === 'deleteRow' && at === 0 && rows.length === 2)
  ) {
    changes.push({ from: rows[0].line.from, to: last.to })
  } else if (action === 'deleteRow') {
    // Promote the first body row to the header, keeping the alignment line.
    changes.push(
      {
        from: rows[0].start,
        to: rows[0].line.to,
        insert: view.state.sliceDoc(rows[2].start, rows[2].line.to),
      },
      { from: rows[2].line.from - 1, to: rows[2].line.to },
    )
  } else {
    for (let i = 0; i < rows.length; i++) {
      const r = rows[i],
        cells = r.cells.map((c) => view.state.sliceDoc(c.from, c.to))
      while (cells.length < widths.length) cells.push('  ')
      if (action === 'deleteColumn') cells.splice(column, 1)
      else cells.splice(column + (action === 'insertColumnRight' ? 1 : 0), 0, i === 1 ? ' --- ' : '  ')
      changes.push({ from: r.start, to: r.line.to, insert: '|' + cells.join('|') + '|' })
    }
  }
  view.dispatch({ changes, userEvent: 'input', scrollIntoView: true })
  view.focus()
}

export const tableMenu = EditorView.domEventHandlers({
  contextmenu(event, view) {
    const cellElement = event.target.closest?.('.mu-table-cell')
    if (!cellElement) return false
    const pos = view.posAtDOM(cellElement),
      table = containing(view.state, pos + 1, 'Table')
    if (!table) return false
    const { rows } = grid(view.state, table)
    const at = rows.findIndex((r) => r.line.from <= pos && r.line.to >= pos)
    const column = rows[at]?.cells.findIndex((c) => c.from <= pos && pos <= c.to)
    if (column == null || column < 0 || at === 1) return false
    event.preventDefault()
    const menu = document.createElement('div')
    menu.className = 'mu-table-context'
    menu.setAttribute('role', 'menu')
    menu.setAttribute('aria-label', 'Table')
    for (const [action, label] of [
      ['insertRowAbove', 'Insert row above'],
      ['insertRowBelow', 'Insert row below'],
      ['deleteRow', 'Delete row'],
      ['insertColumnLeft', 'Insert column left'],
      ['insertColumnRight', 'Insert column right'],
      ['deleteColumn', 'Delete column'],
    ]) {
      const button = menu.appendChild(document.createElement('button'))
      button.type = 'button'
      button.textContent = label
      button.setAttribute('role', 'menuitem')
      button.onclick = () => {
        menu.hidePopover()
        editGrid(view, table, at, column, action)
      }
    }
    menu.popover = 'auto'
    menu.style.left = event.clientX + 'px'
    menu.style.top = event.clientY + 'px'
    view.dom.appendChild(menu)
    menu.showPopover()
    const rect = menu.getBoundingClientRect()
    menu.style.left = Math.max(0, Math.min(event.clientX, window.innerWidth - rect.width)) + 'px'
    menu.style.top = Math.max(0, Math.min(event.clientY, window.innerHeight - rect.height)) + 'px'
    menu.addEventListener('toggle', (e) => {
      if (e.newState === 'closed') menu.remove()
    })
    return true
  },
})

import { Annotation, EditorSelection, Prec } from '@codemirror/state'
import { EditorView, keymap, ViewPlugin } from '@codemirror/view'
import { ensureSyntaxTree, syntaxTree } from '@codemirror/language'
import { deleteMarkupBackward, insertNewlineContinueMarkupCommand } from '@codemirror/lang-markdown'

const standardBreak = insertNewlineContinueMarkupCommand({ nonTightLists: false })

function ancestor(node, name) {
  for (; node; node = node.parent) if (node.name === name) return node
}

// Quote prefixes appear between sibling list items in Lezer's concrete tree.
function sibling(node, direction) {
  let item = node[direction]
  while (item?.name === 'QuoteMark') item = item[direction]
  return item
}

function listInfo(state, pos) {
  const line = state.doc.lineAt(pos),
    tree = syntaxTree(state)
  let node = tree.resolveInner(pos, -1)
  if (ancestor(node, 'FencedCode') || ancestor(node, 'CodeBlock')) return null
  // A trailing line made only of indentation may lie outside its Lezer list.
  if (!ancestor(node, 'ListItem') && line.number > 1 && /^[\t >]+$/.test(line.text)) {
    node = tree.resolveInner(state.doc.line(line.number - 1).to, -1)
  }
  for (; node; node = node.parent) {
    if (node.name === 'Blockquote') break
    if (node.name !== 'ListItem') continue
    const mark = node.getChild('ListMark')
    if (!mark) break
    const first = state.doc.lineAt(mark.from)
    const marker = state.sliceDoc(mark.from, mark.to)
    const rest = state.sliceDoc(mark.to, first.to)
    const gap = /^[ \t]*/.exec(rest)[0] || ' '
    const quoteIndent = state.sliceDoc(first.from, mark.from).replace(/[^>\t ]/g, ' ')
    const indent = quoteIndent + ' '.repeat(marker.length) + gap
    const checked = /^\s*\[[ xX]\](?:[ \t]+|$)/.exec(rest)
    const nextMarker = marker.replace(/^\d+/, (n) => String(Math.min(999999999, Number(n) + 1)))
    const sibling = quoteIndent + nextMarker + gap + (checked ? '[ ] ' : '')
    if (line.number > state.doc.lineAt(node.to).number && line.text !== indent) return null
    return {
      node,
      first,
      mark,
      marker,
      indent,
      sibling,
      body: mark.to + (checked?.[0].length ?? Math.min(gap.length, rest.length)),
    }
  }
  return null
}

function insert(view, from, to, text, head = from + text.length) {
  view.dispatch({
    changes: { from, to, insert: text },
    selection: { anchor: head },
    scrollIntoView: true,
    userEvent: 'input.type',
  })
  return true
}

function newLine(view, detail) {
  if (view.composing || view.state.selection.ranges.length !== 1) return false
  const state = view.state,
    sel = state.selection.main,
    line = state.doc.lineAt(sel.from)
  if (state.doc.lineAt(sel.to).number !== line.number) return false
  const info = listInfo(state, sel.from)
  if (info) {
    if (sel.from < info.body) return false
    if (detail) return insert(view, sel.from, sel.to, '\n' + info.indent)
    if (line.number !== info.first.number && line.text === info.indent)
      return insert(view, line.from, line.to, info.sibling)
    if (
      line.text.trim() &&
      sel.empty &&
      info.first.number === line.number &&
      line.to === info.body &&
      sibling(info.node, 'prevSibling')
    ) {
      const quote = info.sibling.match(/^(?:[ \t]*>[ \t]?)*/)[0]
      return insert(view, line.from, line.to, '\n' + quote)
    }
    return insert(view, sel.from, sel.to, '\n' + info.sibling)
  }
  if (detail && !ancestor(syntaxTree(state).resolveInner(sel.from, -1), 'Blockquote')) return false
  return standardBreak(view)
}

function indentItem(view, out) {
  if (view.composing || view.state.selection.ranges.length !== 1) return false
  const { state } = view,
    { doc } = state,
    sel = state.selection.main
  const first =
    listInfo(state, Math.min(sel.from + 1, doc.lineAt(sel.from).to, sel.to || doc.length)) ??
    listInfo(state, sel.from)
  if (!first) return false
  const priorList = sibling(first.node.parent, 'prevSibling')
  const target = out
    ? ancestor(first.node.parent.parent, 'ListItem')
    : (sibling(first.node, 'prevSibling') ?? (priorList?.name.endsWith('List') ? priorList.lastChild : null))
  if (!target || target.name !== 'ListItem') return true
  const targetMark = target.getChild('ListMark'),
    targetLine = doc.lineAt(targetMark.from)
  const targetText = state.sliceDoc(targetMark.from, targetMark.to)
  const targetWidth = out
    ? 0
    : targetText.length + (/^[ \t]+/.exec(state.sliceDoc(targetMark.to, targetLine.to))?.[0].length ?? 1)
  const delta = targetMark.from - targetLine.from + targetWidth - (first.mark.from - first.first.from)
  if (out ? delta >= 0 : delta <= 0) return true
  let number = 0
  if (out && /^\d/.test(targetText)) number = parseInt(targetText, 10) + 1
  if (!out && /^\d/.test(first.marker)) {
    const children = target.lastChild
    const marker = children?.name === 'OrderedList' && children.lastChild?.getChild('ListMark')
    const prev = marker && state.sliceDoc(marker.from, marker.to)
    number = prev && prev.at(-1) === first.marker.at(-1) ? parseInt(prev, 10) + 1 : 1
  }
  const changes = []
  let item = first.node
  const lastPos = Math.max(sel.from, sel.to - 1)
  while (item?.name === 'ListItem') {
    const mark = item.getChild('ListMark'),
      row = doc.lineAt(mark.from)
    let end = doc.lineAt(item.to).number
    // Lezer excludes a pending, whitespace-only detail line from its item.
    if (end < doc.lines && /^(?=.*\s)[ \t>]+$/.test(doc.line(end + 1).text)) end++
    const marker = state.sliceDoc(mark.from, mark.to)
    const digits = number && /^\d/.test(marker) ? String(Math.min(999999999, number++)) : ''
    const oldDigits = digits ? marker.length - 1 : 0
    for (let n = row.number; n <= end; n++) {
      const line = doc.line(n)
      const prefix = /^(?:[ \t]*>[ \t]?)*/.exec(row.text.slice(0, mark.from - row.from))[0]
      const from = line.from + Math.min(prefix.length, line.text.length)
      const spaces = /^[ \t]*/.exec(doc.sliceString(from, line.to))[0].length
      const localDelta = delta + (n === row.number ? 0 : digits.length - oldDigits)
      const replacement = ' '.repeat(Math.max(0, spaces + localDelta)) + (n === row.number ? digits : '')
      changes.push({ from, to: from + spaces + (n === row.number ? oldDigits : 0), insert: replacement })
    }
    if (end >= doc.lineAt(lastPos).number) break
    item = sibling(item, 'nextSibling')
  }
  if (!item) return false
  view.dispatch({ changes, userEvent: 'input.indent', scrollIntoView: true })
  return true
}

function toggleMarkup(open, close = open) {
  return (view) => {
    if (view.composing) return false
    const { state } = view
    const result = state.changeByRange((range) => {
      const { from, to } = range,
        value = state.sliceDoc(from, to)
      let left = open,
        right = close
      if (left === '`' && value.includes('`')) {
        while (value.includes(left)) left += '`'
        right = left
        if (value.startsWith('`') || value.endsWith('`')) {
          left += ' '
          right = ' ' + right
        }
      }
      const wrapped =
        from >= left.length &&
        state.sliceDoc(from - left.length, from) === left &&
        state.sliceDoc(to, to + right.length) === right
      if (range.empty && !wrapped && state.sliceDoc(to, to + right.length) === right)
        return { range: EditorSelection.cursor(to + right.length) }
      const offset = wrapped ? -left.length : left.length
      const changes = wrapped
        ? { from: from - left.length, to: to + right.length, insert: value }
        : { from, to, insert: left + value + right }
      return { changes, range: EditorSelection.range(range.anchor + offset, range.head + offset) }
    })
    view.dispatch({ ...result, userEvent: 'input', scrollIntoView: true })
    return true
  }
}

const boundary = /(?<=\p{Script=Han})(?=[a-zA-Z0-9])|(?<=[a-zA-Z0-9])(?=\p{Script=Han})/gu
function spacingChanges(state, from, to) {
  // Most edits do not touch a Han/ASCII boundary.
  const sample = state.doc.sliceString(Math.max(0, from - 2), Math.min(state.doc.length, to + 2))
  if (!/[\p{Script=Han}]/u.test(sample) || !/[A-Za-z0-9]/.test(sample)) return []
  const changes = [],
    tree = ensureSyntaxTree(state, to, from === 0 && to === state.doc.length ? 200 : 25)
  if (!tree) return changes
  const first = state.doc.lineAt(from).number,
    last = state.doc.lineAt(to).number
  for (let n = first; n <= last; n++) {
    const line = state.doc.line(n)
    const protectedSpans = [
      ...line.text.matchAll(
        /(?:https?:\/\/|mailto:|www\.)[^\s<>]+|\]\([^\s)]*|<u>[\s\S]*?(?:<\/u>|$)|<[^>]*>?|`+[^`]*`*/gi,
      ),
    ]
    for (const match of line.text.matchAll(boundary)) {
      const pos = line.from + match.index
      if (
        pos < from ||
        pos > to ||
        protectedSpans.some((m) => m.index < match.index && m.index + m[0].length >= match.index)
      )
        continue
      let node = tree.resolveInner(pos)
      for (
        ;
        node &&
        ![
          'InlineCode',
          'FencedCode',
          'CodeBlock',
          'URL',
          'HTMLTag',
          'HTMLBlock',
          'LinkReference',
          'LinkLabel',
          'Autolink',
        ].includes(node.name);
        node = node.parent
      ) {}
      if (!node) changes.push({ from: pos, insert: ' ' })
    }
  }
  return changes
}

const spacingApplied = Annotation.define()

export function formatCJKSpacing(view, from = 0, to = view.state.doc.length, userEvent = 'input') {
  const changes = spacingChanges(view.state, from, to)
  if (changes.length) view.dispatch({ changes, userEvent, annotations: spacingApplied.of(true) })
  return true
}

// DOM composition belongs to CodeMirror until the input method commits. Changing
// its range during preedit can redirect the candidate or move it to another row.
const pendingInput = ViewPlugin.fromClass(
  class {
    constructor(view) {
      this.view = view
      this.from = null
      this.timer = null
    }
    update(update) {
      if (!update.docChanged) return
      for (const tr of update.transactions) {
        if (this.from !== null && tr.docChanged) {
          this.from = tr.changes.mapPos(this.from, -1)
          this.to = tr.changes.mapPos(this.to, 1)
        }
        if (tr.annotation(spacingApplied)) continue
        if (!tr.isUserEvent('input.type')) {
          this.from = this.to = null
          continue
        }
        this.composition = tr.isUserEvent('input.type.compose')
        tr.changes.iterChangedRanges((_a, _b, from, to) => {
          if (from === to) return
          if (this.from === null) this.from = from
          this.from = Math.min(this.from, from)
          this.to = Math.max(this.to ?? to, to)
        })
      }
      if (!this.view.composing && this.from !== null) this.schedule()
    }
    schedule() {
      clearTimeout(this.timer)
      this.timer = setTimeout(() => {
        if (this.view.composing || this.view.destroyed || this.from === null) return
        const from = this.from,
          to = this.to
        this.from = null
        this.to = null
        formatCJKSpacing(this.view, from, to, this.composition ? 'input.type.compose' : 'input.type')
      }, 0)
    }
    destroy() {
      clearTimeout(this.timer)
    }
  },
  {
    eventHandlers: {
      compositionend() {
        this.schedule()
      },
    },
  },
)

export const writingExtensions = [
  Prec.high(
    keymap.of([
      { key: 'Enter', run: (view) => newLine(view, false) },
      { key: 'Shift-Enter', run: (view) => newLine(view, true) },
      { key: 'Tab', run: (view) => indentItem(view, false) },
      { key: 'Shift-Tab', run: (view) => indentItem(view, true) },
      { key: 'Backspace', run: deleteMarkupBackward },
      { key: 'Mod-b', run: toggleMarkup('**') },
      { key: 'Mod-i', run: toggleMarkup('*') },
      { key: 'Mod-u', run: toggleMarkup('<u>', '</u>') },
      { key: 'Mod-e', run: toggleMarkup('`') },
      { key: 'Mod-Shift-s', run: toggleMarkup('~~') },
    ]),
  ),
  EditorView.inputHandler.of((view, from, to, text) => {
    if (text !== ' ' || view.composing || from !== to) return false
    const line = view.state.doc.lineAt(from)
    if (line.to !== from || !/^[ \t]*\[\]$/.test(line.text)) return false
    const node = syntaxTree(view.state).resolveInner(from, -1)
    if (ancestor(node, 'FencedCode') || ancestor(node, 'CodeBlock')) return false
    return insert(view, from - 2, to, '- [ ] ')
  }),
  pendingInput,
]

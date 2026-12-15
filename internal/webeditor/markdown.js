import { MapMode, StateEffect } from '@codemirror/state'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { HighlightStyle, StreamLanguage, syntaxHighlighting, syntaxTree } from '@codemirror/language'
import { javascriptLanguage, typescriptLanguage, jsxLanguage, tsxLanguage } from '@codemirror/lang-javascript'
import { htmlLanguage } from '@codemirror/lang-html'
import { cssLanguage } from '@codemirror/lang-css'
import { go } from '@codemirror/legacy-modes/mode/go'
import { python } from '@codemirror/legacy-modes/mode/python'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { yaml } from '@codemirror/legacy-modes/mode/yaml'
import { rust } from '@codemirror/legacy-modes/mode/rust'
import { Decoration, EditorView, ViewPlugin, WidgetType } from '@codemirror/view'
import { tags } from '@lezer/highlight'
import { decorateTable, tableCommands, tableMenu } from './markdown-table.js'
import { htmlFence, htmlPreviews, previewButton } from './markdown-html.js'
import { writingExtensions } from './markdown-writing.js'
import './markdown.css'

export { insertTable } from './markdown-table.js'
export { formatCJKSpacing } from './markdown-writing.js'

const shellLanguage = StreamLanguage.define(shell)
const yamlLanguage = StreamLanguage.define(yaml)
export const fencedLanguages = new Map(
  Object.entries({
    js: javascriptLanguage,
    javascript: javascriptLanguage,
    json: javascriptLanguage,
    jsx: jsxLanguage,
    ts: typescriptLanguage,
    typescript: typescriptLanguage,
    tsx: tsxLanguage,
    html: htmlLanguage,
    'mu-html': htmlLanguage,
    css: cssLanguage,
    py: StreamLanguage.define(python),
    go: StreamLanguage.define(go),
    sh: shellLanguage,
    bash: shellLanguage,
    zsh: shellLanguage,
    yaml: yamlLanguage,
    yml: yamlLanguage,
    rust: StreamLanguage.define(rust),
  }),
)
fencedLanguages.set('python', fencedLanguages.get('py'))

export const highlighting = HighlightStyle.define([
  { tag: tags.strong, class: 'mu-md-strong' },
  { tag: tags.emphasis, class: 'mu-md-em' },
  { tag: tags.strikethrough, class: 'mu-md-strike' },
  { tag: [tags.processingInstruction, tags.contentSeparator], class: 'mu-md-marker' },
  { tag: tags.link, class: 'mu-md-link' },
  { tag: tags.url, class: 'mu-md-url' },
  { tag: tags.keyword, color: 'var(--mu-code-key)' },
  { tag: [tags.typeName, tags.constant(tags.variableName), tags.bool, tags.null], color: 'var(--mu-code-type)' },
  { tag: tags.function(tags.variableName), color: 'var(--mu-code-string)' },
  { tag: tags.variableName, color: 'var(--mu-code-var)' },
  { tag: [tags.number, tags.string], color: 'var(--mu-code-string)' },
  { tag: tags.comment, color: 'var(--mu-muted)', fontStyle: 'italic' },
])

class TextWidget extends WidgetType {
  constructor(text, className = '') { super(); this.text = text; this.className = className }
  eq(other) { return this.text === other.text && this.className === other.className }
  toDOM() {
    const span = document.createElement('span')
    span.className = this.className
    span.textContent = this.text
    return span
  }
}

class TaskBox extends WidgetType {
  constructor(done, offset) {
    super()
    this.done = done
    this.offset = offset
  }
  eq(other) { return this.done === other.done && this.offset === other.offset }
  toDOM(view) {
    const label = document.createElement('span')
    label.className = 'mu-list-label'
    const input = label.appendChild(document.createElement('input'))
    input.type = 'checkbox'
    input.checked = this.done
    input.disabled = view.state.readOnly
    input.className = 'mu-md-task'
    input.setAttribute('aria-label', this.done ? 'Mark task incomplete' : 'Mark task complete')
    input.onmousedown = (event) => event.preventDefault()
    input.onchange = () => {
      const pos = view.posAtDOM(label) + this.offset
      view.dispatch({
        changes: { from: pos, to: pos + 3, insert: this.done ? '[ ]' : '[x]' },
        userEvent: 'input',
      })
      view.focus()
    }
    return label
  }
}

class NoteLink extends WidgetType {
  constructor(label, href, open) {
    super()
    Object.assign(this, { label, href, open })
  }
  eq(other) {
    return this.label === other.label && this.href === other.href && this.open === other.open
  }
  toDOM() {
    const link = document.createElement('a')
    link.className = 'mu-link-target'
    link.href = '#'
    link.textContent = this.label
    link.onmousedown = (event) => event.preventDefault()
    link.onclick = (event) => {
      event.preventDefault()
      this.open(this.href)
    }
    return link
  }
}

class Footnote extends TextWidget {
  constructor(text, target) { super(text, 'mu-footnote'); this.target = target }
  eq(other) { return super.eq(other) && this.target === other.target }
  toDOM(view) {
    const link = document.createElement('a')
    link.href = '#'
    link.className = this.className
    link.textContent = this.text
    link.setAttribute('aria-label', 'Footnote ' + this.text)
    link.onmousedown = event => event.preventDefault()
    link.onclick = event => {
      event.preventDefault()
      view.dispatch({selection:{anchor:this.target}, effects:EditorView.scrollIntoView(this.target, {y:'start'})})
      view.focus()
    }
    return link
  }
}

class NoteImage extends WidgetType {
  constructor(src, alt, sourceLength, options) {
    super()
    Object.assign(this, { src, alt, sourceLength, options })
  }
  eq(other) {
    return (
      this.src === other.src &&
      this.alt === other.alt &&
      this.sourceLength === other.sourceLength &&
      this.options === other.options
    )
  }
  toDOM(view) {
    const image = document.createElement('img')
    image.alt = this.alt
    image.className = 'mu-md-image'
    image.setAttribute('role', 'button')
    image.tabIndex = 0
    image.onload = () => view.requestMeasure()
    image.onerror = () => {
      if (image.isConnected && this.src.startsWith('attachment?'))
        view.dispatch({effects: imageFailed.of(this.src)})
    }
    image.src = this.src
    if (this.options.openImage) {
      const open = () => {
        const from = view.posAtDOM(image),
          to = Math.min(view.state.doc.length, from + this.sourceLength)
        this.options.openImage(this.src, { from, to, alt: this.alt })
      }
      image.onmousedown = event => event.preventDefault()
      image.onclick = open
      image.onkeydown = event => {
        if (event.key === 'Enter') { event.preventDefault(); open() }
      }
    }
    return image
  }
}

// One rail per nesting level. All siblings share a gutter, including wrapped rows.
function listGeometry(state, list) {
  let depth = 0
  for (let parent = list.parent; parent; parent = parent.parent) if (parent.name === 'ListItem') depth++
  let gutter = 22
  let ordinal = 1
  const items = list.getChildren('ListItem')
  const first = items[0]?.getChild('ListMark')
  const ordered = list.name === 'OrderedList'
  if (ordered && first) ordinal = parseInt(state.sliceDoc(first.from, first.to), 10)
  const labels = new Map()
  for (const item of items) {
    const marker = item.getChild('ListMark')
    if (!marker) continue
    const raw = state.sliceDoc(marker.from, marker.to)
    const text = ordered ? ordinal++ + raw.slice(-1) : depth % 2 ? '◦' : '•'
    labels.set(item.from, text)
    if (ordered) gutter = Math.max(gutter, Math.max(raw.length, text.length) * 9 + 7)
    if (item.getChild('Task')) gutter = Math.max(gutter, 24)
  }
  return { indent: depth * 22, gutter: depth * 22 + gutter, labels }
}

// Lists, code and nested quotes keep their existing gutters and block edges.
export function isProseQuote(node) {
  if (node.parent?.name !== 'Document') return false
  for (let child = node.firstChild; child; child = child.nextSibling) {
    if (child.name !== 'QuoteMark' && child.name !== 'Paragraph') return false
  }
  return true
}

const fontsChanged = StateEffect.define()
const imageFailed = StateEffect.define()

function presentation(options) {
  const tableCache = {widths: new Map()}, missingImages = new Set()
  let editingSelection
  function render(view) {
    const { state } = view,
      tree = syntaxTree(state),
      ranges = [],
      lines = new Set(), lists = new Map()
    const add = (d, from, to = from) => ranges.push(d.range(from, to))
    const mark = (cls, from, to) => {
      if (from < to) add(Decoration.mark({ class: cls }), from, to)
    }
    function lineStyle(n, cls, attributes) {
      const at = state.doc.line(n).from,
        key = at + ' ' + cls
      if (!lines.has(key)) {
        lines.add(key)
        add(Decoration.line({ class: cls, attributes }), at)
      }
    }
    // A palette, comment field or window switch can take focus without
    // moving the source caret. Keep the same layout until selection changes.
    if (view.hasFocus || view.dom.ownerDocument.activeElement === view.contentDOM) editingSelection = state.selection
    const editing = editingSelection === state.selection
    // Selecting across a block must not expand all the markup between the
    // endpoints. Only expose source where the user can actually edit it.
    const touches = (from, to) => editing && state.selection.ranges.some(r =>
      (r.head >= from && r.head <= to) || (r.anchor >= from && r.anchor <= to))
    const inside = (from, to) => editing && state.selection.ranges.some(r =>
      (r.head > from && r.head < to) || (r.anchor > from && r.anchor < to))
    const hide = (from, to) => { if (from < to) add(Decoration.replace({}), from, to) }
    function blockEdges(start, end, type) {
      lineStyle(start.number, 'mu-' + type + '-first')
      lineStyle(end.number, 'mu-' + type + '-last')
    }
    if (state.doc.lines === 1 && state.doc.length === 2 && state.sliceDoc() === '# ')
      lineStyle(1, 'mu-title-placeholder')
    let footnotes
    for (const { from, to } of view.visibleRanges) {
      const first = state.doc.lineAt(from).number,
        last = state.doc.lineAt(to).number
      tree.iterate({
        from,
        to,
        enter(ref) {
          const { name } = ref,
            node = ref.node
          const start = state.doc.lineAt(node.from),
            end = state.doc.lineAt(node.to)
          const selected = touches(start.from, end.to)
          const heading = /^(?:ATX|Setext)Heading([1-6])$/.exec(name)
          if (heading && (name.startsWith('Setext') || /#{1,6}[ \t]/.test(start.text))) {
            const setext = name.startsWith('Setext')
            for (let n = Math.max(start.number, first); n <= Math.min(end.number - Number(setext), last); n++)
              lineStyle(n, 'mu-md-h' + heading[1])
            if (setext && !touches(end.from, end.to)) lineStyle(end.number, 'mu-heading-fold')
          }
          if (name === 'Paragraph' && node.parent?.name === 'Document') {
            for (let n = Math.max(start.number, first); n <= Math.min(end.number, last); n++) {
              const chinese = /\p{Script=Han}/u.test(state.doc.line(n).text)
              lineStyle(n, chinese ? 'mu-prose-line mu-justify' : 'mu-prose-line')
            }
          } else if (name === 'Blockquote') {
            const cls = isProseQuote(node) ? 'mu-md-quote mu-quote-prose' : 'mu-md-quote'
            for (let n = Math.max(start.number, first); n <= Math.min(end.number, last); n++)
              lineStyle(n, cls)
            if (node.parent?.name !== 'Blockquote') blockEdges(start, end, 'quote')
          } else if (name === 'FencedCode' || name === 'CodeBlock') {
            const fenced = name === 'FencedCode'
            const closed = fenced && node.lastChild?.name === 'CodeMark' && end.number > start.number
            const htmlSource = closed && node.parent?.name === 'Document' && htmlFence(start, end)
            if (htmlSource && selected) {
              lineStyle(start.number, 'mu-html-source')
              add(previewButton, start.from)
              if (!touches(start.from, start.to)) lineStyle(start.number, 'mu-html-label')
            }
            const count = end.number - start.number + 1 - Number(fenced) - Number(closed)
            blockEdges(start, end, 'code')
            if (!fenced) blockEdges(start, end, 'indent')
            if (node.parent?.name === 'Document') blockEdges(start, end, 'bordered')
            for (let n = Math.max(start.number, first); n <= Math.min(end.number, last); n++) {
              if (fenced && (n === start.number || (n === end.number && closed))) {
                lineStyle(n, 'mu-md-fence')
                const line = state.doc.line(n)
                // Preserve the fence's 20px row and reveal its full source on entry.
                if (!touches(line.from, line.to))
                  hide(n === start.number ? node.from : node.lastChild.from, line.to)
              } else
                lineStyle(n, 'mu-md-code', {
                  'data-code-line': String(n - start.number + Number(!fenced)),
                  style: '--mu-code-gutter:' + (String(count).length + 5) + 'ch',
                })
            }
          } else if (name === 'ListItem') {
            const list = node.parent, key = list.from + '/' + list.name
            if (!lists.has(key)) lists.set(key, listGeometry(state, list))
            const {indent, gutter, labels} = lists.get(key)
            const attrs = {style: '--mu-indent:' + indent + 'px;--mu-gutter:' + gutter + 'px'}
            lineStyle(start.number, 'mu-md-list', attrs)
            const marker = node.getChild('ListMark')
            if (marker) {
              const task = node.getChild('Task')?.getChild('TaskMarker')
              const prefix = /^\s*$/.test(state.sliceDoc(start.from, marker.from)) ? start.from : marker.from
              let stop = task?.to ?? marker.to
              if (/[ \t]/.test(state.sliceDoc(stop, stop + 1))) stop++
              if (task) {
                const done = /x/i.test(state.sliceDoc(task.from, task.to))
                add(Decoration.replace({widget:new TaskBox(done, task.from - prefix)}), prefix, stop)
              } else if (touches(prefix, stop - 1)) {
                mark('mu-list-source', prefix, stop)
              } else {
                add(Decoration.replace({widget:new TextWidget(labels.get(node.from), 'mu-list-label')}), prefix, stop)
              }
              for (const child of node.getChildren('Paragraph')) {
                const firstLine = state.doc.lineAt(child.from).number
                const lastLine = state.doc.lineAt(child.to).number
                for (let n = Math.max(firstLine, first, start.number + 1); n <= Math.min(lastLine, last); n++) {
                  const line = state.doc.line(n)
                  lineStyle(n, 'mu-list-cont', attrs)
                  const lead = line.text.match(/^[ \t]+/)?.[0]
                  if (lead && !inside(line.from, line.from + lead.length)) hide(line.from, line.from + lead.length)
                }
              }
            }
          } else if (name === 'Table') {
            if (node.parent?.name === 'Document') blockEdges(start, end, 'bordered')
            decorateTable(view, node, add, from, to, tableCache)
            return false
          } else if (name === 'InlineCode') {
            const firstMark = node.firstChild, lastMark = node.lastChild
            if (firstMark && lastMark && firstMark !== lastMark) {
              mark('mu-md-inline-code mu-md-code-pill', firstMark.to, lastMark.from)
            }
          } else if (name === 'HeaderMark' || name === 'QuoteMark') {
            if (node.parent?.name.startsWith('Setext')) return
            const stop = node.to + Number(/[ \t]/.test(state.sliceDoc(node.to, node.to + 1)))
            const headingPrefix = name === 'HeaderMark' && node.parent?.from === node.from
            if (headingPrefix && stop === node.to) return
            const show = headingPrefix
              ? state.selection.ranges.some(r => r.empty && r.head === node.from)
              : touches(node.from, stop - 1)
            if (editing && show && state.doc.length !== 2) mark('mu-md-marker', node.from, node.to)
            else hide(node.from, stop)
          } else if (name === 'EmphasisMark' || name === 'StrikethroughMark' ||
                     (name === 'CodeMark' && node.parent?.name === 'InlineCode')) {
            if (!inside(node.from, node.to)) hide(node.from, node.to)
          } else if (name === 'Entity' && !touches(node.from, node.to)) {
            const decoder = document.createElement('textarea')
            // Lezer's Entity covers a single HTML character reference.
            decoder.innerHTML = state.sliceDoc(node.from, node.to)
            add(Decoration.replace({widget:new TextWidget(decoder.value)}), node.from, node.to)
          } else if (name === 'Escape' && !inside(node.from, node.from + 1)) {
            hide(node.from, node.from + 1)
          } else if (name === 'HTMLTag' && /^<u>$/i.test(state.sliceDoc(node.from, node.to))) {
            let depth = 1
            for (let sib = node.nextSibling; sib; sib = sib.nextSibling) {
              if (sib.name !== 'HTMLTag') continue
              const tag = state.sliceDoc(sib.from, sib.to).toLowerCase()
              if (tag === '<u>') depth++
              if (tag === '</u>' && --depth === 0) {
                if (!inside(node.from, node.to)) hide(node.from, node.to)
                if (!inside(sib.from, sib.to)) hide(sib.from, sib.to)
                mark('mu-md-under', node.to, sib.from)
                break
              }
            }
          } else if (name === 'HorizontalRule') {
            lineStyle(start.number, selected ? 'mu-md-marker' : 'mu-md-rule')
          } else if (
            name === 'Image' &&
            !selected &&
            start.text.trim() === state.sliceDoc(node.from, node.to)
          ) {
            const dest = node.getChild('URL')
            const raw = dest && state.sliceDoc(dest.from, dest.to).replace(/^<|>$/g, '')
            const src = raw && options.resolveImage?.(raw)
            if (src && !missingImages.has(src)) {
              const alt = state.sliceDoc(node.from, node.to).match(/^!\[([^\]]*)\]/)?.[1] || raw.split('/').at(-1) || 'Image'
              add(
                Decoration.replace({ widget: new NoteImage(src, alt, node.to - node.from, options) }),
                node.from,
                node.to,
              )
              lineStyle(start.number, 'mu-image-row')
              return false
            }
          } else if (name === 'Link' || name === 'Autolink') {
            const footnote = /^\[\^([^\]]+)\]$/.exec(state.sliceDoc(node.from, node.to))
            if (footnote && !start.text.match(/^ {0,3}\[\^[^\]]+\]:/) && !touches(node.from, node.to)) {
              // Resolve only after encountering a reference, outside of fenced code.
              if (!footnotes) {
                footnotes = new Map()
                tree.iterate({enter(ref) {
                  if (ref.name === 'FencedCode' || ref.name === 'CodeBlock') return false
                  if (ref.name === 'LinkReference' || ref.name === 'Paragraph') {
                    const line = state.doc.lineAt(ref.from)
                    const label = /^ {0,3}\[\^([^\]]+)\]:/.exec(line.text)
                    if (label && !footnotes.has(label[1])) footnotes.set(label[1], line.from)
                  }
                }})
              }
              if (footnotes.has(footnote[1])) {
                add(Decoration.replace({widget:new Footnote(footnote[1], footnotes.get(footnote[1]))}), node.from, node.to)
                return false
              }
            }
            const url = node.getChild('URL')
            if (url && (options.openLink || options.embedded || state.readOnly)) {
              const href = state.sliceDoc(url.from, url.to).replace(/^<|>$/g, '')
              if (!inside(node.from, node.to) && start.number === end.number) {
                const brackets = node.getChildren('LinkMark')
                const label =
                  name === 'Autolink'
                    ? href
                    : brackets.length >= 2
                      ? state.sliceDoc(brackets[0].to, brackets[1].from)
                      : ''
                if (label) {
                  add(
                    Decoration.replace({ widget: options.openLink
                      ? new NoteLink(label, href, options.openLink)
                      : new TextWidget(label, 'mu-link-target') }),
                    node.from,
                    node.to,
                  )
                  return false
                }
              }
              if (!options.openLink) return
              add(
                Decoration.mark({ class: 'mu-link-target', attributes: { 'data-mu-link': href } }),
                node.from,
                node.to,
              )
            }
          }
        },
      })
    }
    return Decoration.set(ranges, true)
  }
  return ViewPlugin.fromClass(
    class {
      constructor(view) {
        this.fonts = view.dom.ownerDocument.fonts
        this.fontsLoaded = () => {
          tableCache.doc = null
          tableCache.widths.clear()
          view.dispatch({effects: fontsChanged.of(null)})
        }
        this.fonts.addEventListener('loadingdone', this.fontsLoaded)
        tableCache.editing = view.state.selection.main.head
        this.decorations = render(view)
      }
      update(update) {
        if (update.docChanged && tableCache.widths.size) {
          // Carry column measurements with the table when earlier lines move.
          // A replaced table or changed column count gets a fresh layout.
          const widths = new Map()
          for (const [pos, measured] of tableCache.widths) {
            const mapped = update.changes.mapPos(pos, 1, MapMode.TrackAfter)
            if (mapped != null) widths.set(mapped, measured)
          }
          tableCache.widths = widths
        }
        // Keyboard navigation opens the source. Dragging across preview cells
        // keeps their formatted layout stable, including hard line breaks.
        const selection = update.state.selection.main
        if (update.selectionSet && (selection.empty || !update.transactions.some(tr => tr.isUserEvent('select.pointer')))) {
          tableCache.editing = selection.head
        }
        for (const tr of update.transactions) for (const effect of tr.effects) {
          if (effect.is(imageFailed)) missingImages.add(effect.value)
        }
        if (
          update.docChanged ||
          update.focusChanged || update.selectionSet ||
          update.geometryChanged || update.viewportChanged ||
          update.transactions.some(tr => tr.effects.some(effect => effect.is(fontsChanged) || effect.is(imageFailed))) ||
          syntaxTree(update.startState) !== syntaxTree(update.state)
        )
          this.decorations = render(update.view)
      }
      destroy() { this.fonts.removeEventListener('loadingdone', this.fontsLoaded) }
    },
    {
      decorations: (value) => value.decorations,
      eventHandlers: {
        mousedown(event, view) {
          if (event.button !== 0 || !event.target.closest?.('.mu-title-placeholder')) return false
          if (view.state.doc.length !== 2 || view.state.sliceDoc() !== '# ') return false
          event.preventDefault()
          view.dispatch({ selection: { anchor: 2 } })
          view.focus()
          return true
        },
        click(event) {
          const link = event.target.closest?.('[data-mu-link]')
          if (link && (event.metaKey || event.ctrlKey)) {
            event.preventDefault()
            options.openLink(link.dataset.muLink)
            return true
          }
          return false
        },
      },
    },
  )
}

export function markdownExtensions(options = {}) {
  return [
    markdown({
      base: markdownLanguage,
      codeLanguages: (name) => fencedLanguages.get(name.toLowerCase()) ?? null,
      addKeymap: false,
      completeHTMLTags: false,
    }),
    syntaxHighlighting(highlighting),
    EditorView.lineWrapping,
    options.readOnly ? [] : [tableCommands, tableMenu, writingExtensions],
    htmlPreviews,
    presentation(options),
  ]
}

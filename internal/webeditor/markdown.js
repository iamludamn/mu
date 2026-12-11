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
import { writingExtensions } from './markdown-writing.js'
import './markdown.css'

export { insertTable } from './markdown-table.js'
export { formatCJKSpacing } from './markdown-writing.js'

const shellLanguage = StreamLanguage.define(shell)
const yamlLanguage = StreamLanguage.define(yaml)
const fencedLanguages = new Map(
  Object.entries({
    js: javascriptLanguage,
    javascript: javascriptLanguage,
    json: javascriptLanguage,
    jsx: jsxLanguage,
    ts: typescriptLanguage,
    typescript: typescriptLanguage,
    tsx: tsxLanguage,
    html: htmlLanguage,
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

const highlighting = HighlightStyle.define([
  { tag: tags.strong, class: 'mu-md-strong' },
  { tag: tags.emphasis, class: 'mu-md-em' },
  { tag: tags.strikethrough, class: 'mu-md-strike' },
  { tag: tags.monospace, class: 'mu-md-inline-code' },
  { tag: [tags.processingInstruction, tags.contentSeparator], class: 'mu-md-marker' },
  { tag: tags.link, class: 'mu-md-link' },
  { tag: tags.url, class: 'mu-md-url' },
  { tag: tags.keyword, color: '#6d28d9' },
  { tag: tags.typeName, color: '#0369a1' },
  { tag: [tags.number, tags.string], color: '#0f766e' },
  { tag: tags.comment, color: '#686b73' },
])

class TaskBox extends WidgetType {
  constructor(done) {
    super()
    this.done = done
  }
  eq(other) {
    return this.done === other.done
  }
  toDOM(view) {
    const input = document.createElement('input')
    input.type = 'checkbox'
    input.checked = this.done
    input.className = 'mu-md-task'
    input.setAttribute('aria-label', this.done ? 'Mark task incomplete' : 'Mark task complete')
    input.onmousedown = (event) => event.preventDefault()
    input.onchange = () => {
      const pos = view.posAtDOM(input)
      view.dispatch({
        changes: { from: pos, to: pos + 3, insert: this.done ? '[ ]' : '[x]' },
        userEvent: 'input',
      })
      view.focus()
    }
    return input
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
    image.onload = () => view.requestMeasure()
    image.src = this.src
    if (this.options.openImage)
      image.onclick = () => {
        const from = view.posAtDOM(image),
          to = Math.min(view.state.doc.length, from + this.sourceLength)
        this.options.openImage(this.src, { from, to, alt: this.alt })
      }
    return image
  }
}

function presentation(options) {
  function render(view) {
    const { state } = view,
      tree = syntaxTree(state),
      ranges = [],
      lines = new Set()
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
    if (state.doc.lines === 1 && state.doc.length === 2 && state.sliceDoc() === '# ')
      lineStyle(1, 'mu-title-placeholder')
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
          const selected = state.selection.ranges.some((r) => r.from <= end.to && r.to >= start.from)
          const heading = /^(?:ATX|Setext)Heading([1-6])$/.exec(name)
          if (heading && (name.startsWith('Setext') || /^\s*#{1,6}[ \t]/.test(start.text)))
            lineStyle(start.number, 'mu-md-h' + heading[1])
          if (name === 'Blockquote' || name === 'FencedCode' || name === 'CodeBlock') {
            for (let n = Math.max(start.number, first); n <= Math.min(end.number, last); n++) {
              if (name === 'Blockquote') lineStyle(n, 'mu-md-quote')
              else if (
                name === 'FencedCode' &&
                (n === start.number || (n === end.number && node.lastChild?.name === 'CodeMark'))
              )
                lineStyle(n, 'mu-md-fence')
              else
                lineStyle(n, 'mu-md-code', {
                  'data-code-line': String(n - start.number + (name === 'CodeBlock' ? 1 : 0)),
                })
            }
          } else if (name === 'ListItem') {
            lineStyle(start.number, 'mu-md-list')
          } else if (name === 'Table') {
            decorateTable(view, node, add, from, to)
            return false
          } else if (name === 'TaskMarker') {
            add(
              Decoration.replace({ widget: new TaskBox(/x/i.test(state.sliceDoc(node.from, node.to))) }),
              node.from,
              node.to,
            )
          } else if (
            name === 'HeaderMark' ||
            name === 'QuoteMark' ||
            name === 'EmphasisMark' ||
            name === 'StrikethroughMark' ||
            name === 'CodeMark'
          ) {
            // Conceal the heading prefix once the caret passes the separating space.
            // Moving the caret back into it reveals the source for editing.
            const headingPrefix =
              name === 'HeaderMark' &&
              node.from === start.from &&
              /[ \t]/.test(state.sliceDoc(node.to, node.to + 1))
            const inPrefix = state.selection.ranges.some((r) => r.from < node.to + 1 && r.to >= node.from)
            if (headingPrefix ? !inPrefix || state.doc.length === 2 : !selected && name !== 'CodeMark') {
              let hideTo = node.to
              if (
                (name === 'HeaderMark' || name === 'QuoteMark') &&
                state.sliceDoc(hideTo, hideTo + 1) === ' '
              )
                hideTo++
              add(Decoration.replace({}), node.from, hideTo)
            } else mark('mu-md-marker', node.from, node.to)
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
            if (src) {
              const alt = state.sliceDoc(node.from, node.to).match(/^!\[([^\]]*)\]/)?.[1] || ''
              add(
                Decoration.replace({ widget: new NoteImage(src, alt, node.to - node.from, options) }),
                node.from,
                node.to,
              )
              lineStyle(start.number, 'mu-image-row')
              return false
            }
          } else if (name === 'Link' || name === 'Autolink') {
            const url = node.getChild('URL')
            if (url && options.openLink) {
              const href = state.sliceDoc(url.from, url.to).replace(/^<|>$/g, '')
              const editing = state.selection.ranges.some((r) => r.from <= node.to && r.to >= node.from)
              if (!editing && start.number === end.number) {
                const brackets = node.getChildren('LinkMark')
                const label =
                  name === 'Autolink'
                    ? href
                    : brackets.length >= 2
                      ? state.sliceDoc(brackets[0].to, brackets[1].from)
                      : ''
                if (label) {
                  add(
                    Decoration.replace({ widget: new NoteLink(label, href, options.openLink) }),
                    node.from,
                    node.to,
                  )
                  return false
                }
              }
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
        this.decorations = render(view)
      }
      update(update) {
        if (
          update.docChanged ||
          update.selectionSet ||
          update.viewportChanged ||
          syntaxTree(update.startState) !== syntaxTree(update.state)
        )
          this.decorations = render(update.view)
      }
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
    tableCommands,
    tableMenu,
    writingExtensions,
    presentation(options),
  ]
}

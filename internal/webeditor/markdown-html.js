import { StateEffect, StateField } from '@codemirror/state'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, WidgetType } from '@codemirror/view'

// Parse in inert template content. Only static HTML and presentation attributes
// cross into srcdoc. In particular, sandbox alone doesn't prevent self-navigation
// (links, meta refresh) or resource requests.
const tags = new Set(('style article section header footer main aside div span p h1 h2 h3 h4 h5 h6 ' +
  'strong em b i u s small sub sup mark br hr blockquote pre code kbd samp time abbr ' +
  'ul ol li dl dt dd figure figcaption table caption thead tbody tfoot tr th td ' +
  'progress meter').split(' '))
const attributes = new Set('class id style title lang dir role aria-label aria-hidden colspan rowspan scope start value min max low high optimum'.split(' '))

function frameDocument(doc, source) {
  const template = doc.createElement('template')
  template.innerHTML = source
  for (const el of template.content.querySelectorAll('*')) {
    if (el.namespaceURI !== 'http://www.w3.org/1999/xhtml' || !tags.has(el.localName)) {
      el.remove()
      continue
    }
    for (const attr of [...el.attributes]) {
      if (!attributes.has(attr.name)) el.removeAttributeNode(attr)
    }
  }
  return `<!doctype html><meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
    <style>:root{color-scheme:light dark}body{margin:0;font:15px/1.5 system-ui;overflow-wrap:anywhere}*{box-sizing:border-box}</style>
    <body>${template.innerHTML}`
}

class HTMLPreview extends WidgetType {
  constructor(source, height) {
    super()
    this.source = source
    this.height = height
  }
  eq(other) { return this.source === other.source && this.height === other.height }
  get estimatedHeight() { return this.height + 32 }
  toDOM(view) {
    const doc = view.dom.ownerDocument
    const box = doc.createElement('div')
    box.className = 'mu-html-preview'
    const frame = doc.createElement('iframe')
    frame.title = 'HTML preview'
    frame.setAttribute('sandbox', '')
    frame.referrerPolicy = 'no-referrer'
    frame.height = this.height
    frame.srcdoc = frameDocument(doc, this.source)
    const edit = doc.createElement('button')
    edit.type = 'button'
    edit.textContent = 'Edit HTML'
    edit.addEventListener('click', () => {
      const start = view.state.doc.lineAt(view.posAtDOM(box))
      view.focus()
      view.dispatch({ effects: focus.of(true), selection: { anchor: start.to + 1 }, scrollIntoView: true })
    })
    box.append(frame, edit)
    return box
  }
}

function previews(state) {
  const ranges = []
  for (let node = syntaxTree(state).topNode.firstChild; node; node = node.nextSibling) {
    if (node.name !== 'FencedCode' || node.lastChild?.name !== 'CodeMark') continue
    const start = state.doc.lineAt(node.from), end = state.doc.lineAt(node.to)
    const match = /^ {0,3}(?:`{3,}|~{3,})mu-html(?: +height=(\d{2,3}))?\s*$/.exec(start.text)
    if (!match || end.number <= start.number + 1 || end.to - start.from > 65536) continue
    const height = Math.max(64, Math.min(800, Number(match[1] ?? 200)))
    const widget = new HTMLPreview(state.sliceDoc(start.to + 1, end.from), height)
    ranges.push(Decoration.replace({ block: true, widget }).range(start.from, end.to))
  }
  return Decoration.set(ranges)
}

// Multiline replacements must be provided directly, before viewport layout.
const focus = StateEffect.define()
const blocks = StateField.define({
  create(state) {
    const all = previews(state)
    return { focused: false, all, decorations: all }
  },
  update(value, tr) {
    const focused = tr.effects.find(e => e.is(focus))?.value ?? value.focused
    const changed = tr.docChanged || syntaxTree(tr.startState) !== syntaxTree(tr.state)
    if (!changed && focused === value.focused && !tr.selection) return value
    const all = changed ? previews(tr.state) : value.all
    // Cursor movement only filters cached widgets, without reparsing their source.
    const decorations = focused && all.size ? all.update({
      filter: (from, to) => !tr.state.selection.ranges.some(r => r.from < to && r.to > from),
    }) : all
    return { focused, all, decorations }
  },
  provide: field => EditorView.decorations.from(field, value => value.decorations),
})

export const htmlPreviews = [blocks, EditorView.focusChangeEffect.of((_, focused) => focus.of(focused))]

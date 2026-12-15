import { StateEffect, StateField } from '@codemirror/state'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, keymap, WidgetType } from '@codemirror/view'
import { blockTheme } from './html-blocks.js'
import { umlTheme } from './html-uml.js'
import { htmlTheme } from './html-theme.js'
import { actionButton } from './controls.js'

// Parse in inert template content. Only static HTML and presentation attributes
// cross into srcdoc. In particular, sandbox alone doesn't prevent self-navigation
// (links, meta refresh) or resource requests.
const tags = new Set(('style article section header footer main aside div span p h1 h2 h3 h4 h5 h6 ' +
  'strong em b i u s small sub sup mark br wbr hr blockquote pre code kbd samp time abbr ' +
  'ul ol li dl dt dd figure figcaption table caption thead tbody tfoot tr th td ' +
  'progress meter').split(' '))
const attributes = new Set('class id style title lang dir role aria-label aria-hidden colspan rowspan scope start value min max low high optimum'.split(' '))

export const previewCSS = htmlTheme + blockTheme + umlTheme

export function cleanHTML(doc, source) {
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
  return template
}

function frameDocument(template) {
  return `<!doctype html><meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
    <style>${previewCSS}</style>
    <body>${template.innerHTML}`
}

function toggle(inSource, onClick) {
  const button = actionButton(inSource ? 'Preview HTML' : 'Edit HTML', inSource ? 'eye' : 'code', onClick)
  button.classList.add('mu-html-toggle')
  if (inSource) button.append('Preview')
  // Keep focus in the editor until the click has changed the selection.
  button.addEventListener('mousedown', event => event.preventDefault())
  return button
}

class PreviewButton extends WidgetType {
  eq() { return true }
  toDOM(view) {
    const button = toggle(true, () => showPreview(view, view.posAtDOM(button)))
    button.title = 'Preview HTML (Esc)'
    return button
  }
}

export const previewButton = Decoration.widget({ widget: new PreviewButton(), side: -1 })

export function previewFrame(doc, {source, height, narrow}, {readOnly = false} = {}) {
  const template = cleanHTML(doc, source)
  if (readOnly && !template.content.textContent.trim() && !template.content.firstElementChild) return
  const frame = doc.createElement('iframe')
  frame.title = 'HTML preview'
  frame.setAttribute('sandbox', '')
  frame.referrerPolicy = 'no-referrer'
  frame.height = height
  if (narrow) {
    frame.className = 'mu-html-responsive'
    frame.style.setProperty('--mu-narrow-height', narrow + 'px')
  }
  if (readOnly) {
    frame.inert = true
    frame.tabIndex = -1
  }
  frame.srcdoc = frameDocument(template)
  return frame
}

class HTMLPreview extends WidgetType {
  constructor(source, height, narrow) {
    super()
    this.source = source
    this.height = height
    this.narrow = narrow
  }
  eq(other) { return this.source === other.source && this.height === other.height && this.narrow === other.narrow }
  get estimatedHeight() { return this.height + 16 }
  toDOM(view) {
    const doc = view.dom.ownerDocument
    const box = doc.createElement('div')
    box.className = 'mu-html-preview'
    const frame = previewFrame(doc, this)
    const edit = toggle(false, () => {
      const start = view.state.doc.lineAt(view.posAtDOM(box))
      view.focus()
      view.dispatch({ effects: focus.of(true), selection: { anchor: start.to + 1 }, scrollIntoView: true })
    })
    if (view.state.readOnly) {
      edit.title = 'View HTML source'
      edit.setAttribute('aria-label', edit.title)
      box.append(frame, edit)
      return box
    }
    const comment = actionButton('评论整个 HTML 块', 'comment')
    comment.classList.add('mu-html-toggle', 'mu-html-comment')
    comment.addEventListener('mousedown', event => event.preventDefault())
    box.append(frame, edit, comment)
    return box
  }
}

export function htmlFence(start, end) {
  if (end.number <= start.number + 1 || end.to - start.from > 65536) return null
  return /^ {0,3}(?:`{3,}|~{3,})mu-html(?: +height=(\d{2,3}))?(?: +narrow=(\d{2,3}))?\s*$/.exec(start.text)
}

function previewHeight(value) {
  return Math.max(64, Math.min(800, Number(value)))
}

export function* htmlBlocks(doc, tree) {
  for (let node = tree.topNode.firstChild; node; node = node.nextSibling) {
    if (node.name !== 'FencedCode' || node.lastChild?.name !== 'CodeMark') continue
    const start = doc.lineAt(node.from), end = doc.lineAt(node.to)
    const match = htmlFence(start, end)
    if (!match) continue
    yield { start, end, source: doc.sliceString(start.to + 1, end.from),
      height: previewHeight(match[1] ?? 200), narrow: match[2] && previewHeight(match[2]) }
  }
}

function previews(state) {
  const ranges = []
  for (const { start, end, source, height, narrow } of htmlBlocks(state.doc, syntaxTree(state))) {
    const widget = new HTMLPreview(source, height, narrow)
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

// Use the current replacement range, not a captured offset or a search for
// the source. CodeMirror can reuse an identical widget after nearby edits.
export function htmlPreviewRange(view, box) {
  const start = view.posAtDOM(box)
  const cursor = view.state.field(blocks).decorations.iter(start)
  if (cursor.value && cursor.from === start) return {from:start, to:cursor.to}
}

// Move focus to the rendered block's edit button. A caret left on the
// boundary of a block replacement would span the full height of the iframe.
function showPreview(view, start) {
  view.contentDOM.blur()
  view.dispatch({ effects: focus.of(false) })
  for (const box of view.contentDOM.querySelectorAll('.mu-html-preview')) {
    if (view.posAtDOM(box) === start) {
      box.querySelector('button').focus({ preventScroll: true })
      break
    }
  }
  return true
}

export const htmlPreviews = [
  blocks,
  EditorView.focusChangeEffect.of((_, focused) => focus.of(focused)),
  keymap.of([{
    key: 'Escape',
    run(view) {
      const { state } = view
      const { head } = state.selection.main
      let start
      state.field(blocks).all.between(head, head, (from, to) => {
        if (from < head && head < to) start = from
      })
      return start != null && showPreview(view, start)
    },
  }]),
]

import {syntaxTree} from '@codemirror/language'
import {StateField} from '@codemirror/state'
import {Decoration, EditorView, WidgetType, keymap} from '@codemirror/view'
import {openUISource} from './agui-lang.js'
import {mountOpenUI} from './agui-view.jsx'
import './agui.css'

class OpenUIBlock extends WidgetType {
  constructor(source) { super(); this.source = source }
  eq(other) { return this.source === other.source }
  // A replaced block otherwise gives the caret the height of the entire graph.
  // The source button supplies a single line of height at the current zoom.
  coordsAt(dom, pos) {
    const block = dom.getBoundingClientRect()
    const line = dom.lastElementChild.getBoundingClientRect()
    const left = pos ? block.right : block.left
    const top = pos ? line.top : block.top
    return {left, right: left, top, bottom: top + line.height}
  }
  destroy(dom) { dom.unmountOpenUI?.() }
  toDOM(view) {
    const doc = view.dom.ownerDocument, el = doc.createElement('div')
    el.className = 'mu-agui'
    const content = doc.createElement('div')
    el.append(content)
    try {
      el.unmountOpenUI = mountOpenUI(content, this.source, () => view.requestMeasure())
    } catch (err) {
      const error = doc.createElement('p')
      error.className = 'mu-agui-error'
      error.textContent = 'OpenUI: ' + err.message
      el.append(error)
    }
    const edit = doc.createElement('button')
    edit.type = 'button'
    edit.className = 'mu-agui-source'
    edit.title = 'Edit OpenUI source · Escape to preview'
    edit.textContent = 'View source'
    edit.addEventListener('click', () => {
      const start = view.state.doc.lineAt(view.posAtDOM(el))
      view.dispatch({selection: {anchor: start.to + 1}, scrollIntoView: true})
      view.focus()
    })
    el.append(edit)
    return el
  }
}

// Block replacements affect line heights and must be provided directly to CodeMirror.
function blocks(state) {
  const ranges = []
  syntaxTree(state).iterate({enter(ref) {
    if (ref.name === 'Document') return
    if (ref.name === 'FencedCode') {
      const source = openUISource(state, ref.node)
      if (source !== null) {
        ranges.push(Decoration.replace({widget: new OpenUIBlock(source), block: true})
          .range(state.doc.lineAt(ref.from).from, ref.to))
      }
    }
    return false
  }})
  return Decoration.set(ranges)
}

const blockField = StateField.define({
  create(state) {
    for (const chunk of state.doc.iter()) if (/openui/i.test(chunk)) return blocks(state)
    return null
  },
  update(value, tr) {
    // Ordinary Markdown notes only need a bounded look around inserted or deleted text.
    if (value === null) {
      let found = false
      tr.changes.iterChangedRanges((_from, _to, from, to) => {
        if (!found) found = /openui/i.test(tr.state.sliceDoc(Math.max(0, from - 5), Math.min(tr.state.doc.length, to + 5)))
      })
      return found ? blocks(tr.state) : null
    }
    return tr.docChanged || syntaxTree(tr.state) !== syntaxTree(tr.startState) ? blocks(tr.state) : value
  },
  provide: field => EditorView.decorations.compute([field, 'selection'], state =>
    (state.field(field) ?? Decoration.none).update({filter: (from, to) =>
      !state.selection.ranges.some(range => range.to > from && range.from < to)})),
})

export const aguiExtensions = [blockField, keymap.of([{key: 'Escape', run(view) {
  const {head, empty} = view.state.selection.main
  if (!empty) return false
  let end
  view.state.field(blockField)?.between(head, head, (from, to) => { if (head > from && head < to) end = to })
  if (end === undefined) return false
  view.dispatch({selection: {anchor: end}})
  return true
}}])]

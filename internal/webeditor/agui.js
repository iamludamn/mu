import {syntaxTree} from '@codemirror/language'
import {StateField} from '@codemirror/state'
import {Decoration, EditorView, WidgetType, keymap} from '@codemirror/view'
import {createParser} from '@openuidev/lang-core'
import catalog from '../backend/agui.json' with {type: 'json'}

import {renderDiagram} from './agui-diagram.js'

const schemas = {
  string: {type: 'string'},
  strings: {type: 'array', items: {type: 'string'}},
  components: {type: 'array'},
  columns: {type: 'array'},
}
const defs = Object.fromEntries(Object.entries(catalog.components).map(([name, signature]) => {
  const args = signature.map(arg => arg.split(':'))
  return [name, {properties: Object.fromEntries(args.map(([key, type]) => [key, schemas[type]])),
    required: args.map(([key]) => key)}]
}))
const parser = createParser({$defs: defs, properties: defs})
const maxSource = 16384

function parseBlock(source) {
  if (source.length > maxSource) throw Error('This OpenUI block is too large.')
  const {root, meta, stateDeclarations, queryStatements, mutationStatements} = parser.parse(source)
  if (meta.errors.length) throw Error(meta.errors[0].message)
  if (meta.unresolved.length) throw Error('Unresolved reference: ' + meta.unresolved[0])
  if (!root || root.statementId !== 'root' || meta.incomplete) throw Error('Expected a complete root component.')
  if (Object.keys(stateDeclarations).length || queryStatements.length || mutationStatements.length)
    throw Error('Mu supports static OpenUI components only.')
  return root
}

function renderBlock(doc, root) {
  let remaining = 256, cells = 2048
  function check(node) {
    if (--remaining < 0) throw Error('This OpenUI block has too many components.')
    if (node?.type !== 'element' || node.partial || node.hasDynamicProps)
      throw Error('Expected a complete static component.')
  }
  function text(tag, value) {
    if (typeof value !== 'string') throw Error('Expected a string.')
    const el = doc.createElement(tag)
    el.textContent = value
    return el
  }
  function table(columns) {
    if (!Array.isArray(columns) || !columns.length) throw Error('Table needs at least one column.')
    const el = doc.createElement('table'), head = el.createTHead().insertRow()
    const body = el.createTBody()
    for (const [index, col] of columns.entries()) {
      check(col)
      if (col.typeName !== 'Col' || !Array.isArray(col.props.values)) throw Error('Table expects Col components.')
      const {label, values} = col.props
      cells -= values.length + 1
      if (cells < 0) throw Error('This OpenUI block has too many table cells.')
      if (index && body.rows.length !== values.length) throw Error('Table columns must have the same length.')
      head.append(text('th', label))
      for (const [row, value] of values.entries()) (index ? body.rows[row] : body.insertRow()).append(text('td', value))
    }
    return el
  }
  function render(node) {
    check(node)
    const {typeName, props} = node
    if (typeName === 'Heading') return text('h3', props.text)
    if (typeName === 'TextContent') return text('p', props.text)
    if (typeName === 'Diagram') return renderDiagram(doc, props, check)
    if (typeName === 'Table') return table(props.columns)
    if (!['Stack', 'Card', 'Details'].includes(typeName) || !Array.isArray(props.children))
      throw Error('Expected a layout or text component.')
    const el = doc.createElement(typeName === 'Details' ? 'details' : 'div')
    el.className = 'mu-agui-' + typeName.toLowerCase()
    if (typeName === 'Details') el.append(text('summary', props.label))
    for (const child of props.children) el.append(render(child))
    return el
  }
  return render(root)
}

class OpenUIBlock extends WidgetType {
  constructor(source) { super(); this.source = source }
  eq(other) { return this.source === other.source }
  toDOM(view) {
    const doc = view.dom.ownerDocument, el = doc.createElement('div')
    el.className = 'mu-agui'
    try {
      el.append(renderBlock(doc, parseBlock(this.source)))
    } catch (err) {
      const error = doc.createElement('p')
      error.className = 'mu-agui-error'
      error.textContent = 'OpenUI: ' + err.message
      el.append(error)
    }
    const edit = doc.createElement('button')
    edit.type = 'button'
    edit.textContent = 'View source'
    edit.addEventListener('click', () => {
      const start = view.state.doc.lineAt(view.posAtDOM(el))
      view.dispatch({selection: {anchor: start.to}, scrollIntoView: true})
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
      const node = ref.node, info = node.getChild('CodeInfo'), close = node.lastChild
      if (info && state.sliceDoc(info.from, info.to) === 'openui' && close?.name === 'CodeMark' && close.from > info.to) {
        // Read only up to the limit, even when a synced note contains a very large fence.
        const start = state.doc.lineAt(info.to).to + 1
        const end = state.doc.lineAt(close.from).from
        const source = state.sliceDoc(start, Math.min(end, start + maxSource + 1))
        ranges.push(Decoration.replace({widget: new OpenUIBlock(source), block: true})
          .range(state.doc.lineAt(node.from).from, node.to))
      }
    }
    return false
  }})
  return Decoration.set(ranges)
}

const blockField = StateField.define({
  create(state) {
    for (const chunk of state.doc.iter()) if (chunk.includes('openui')) return blocks(state)
    return null
  },
  update(value, tr) {
    // Ordinary Markdown notes only need a bounded look around inserted or deleted text.
    if (value === null) {
      let found = false
      tr.changes.iterChangedRanges((_from, _to, from, to) => {
        if (!found) found = tr.state.sliceDoc(Math.max(0, from - 5), Math.min(tr.state.doc.length, to + 5)).includes('openui')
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

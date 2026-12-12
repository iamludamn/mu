import {createParser, parseExpression, split, tokenize, walkAST} from '@openuidev/lang-core'
import catalog from '../backend/agui.json' with {type: 'json'}

const schemas = {
  string: {type: 'string'},
  number: {type: 'number'},
  strings: {type: 'array', items: {type: 'string'}},
  numbers: {type: 'array', items: {type: 'number'}},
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

// Do not count the Markdown separator before the closing fence as part of the source.
// Keep one extra character to flag an oversized block without copying the entire note.
export function openUISource(state, node) {
  const info = node.getChild('CodeInfo'), close = node.lastChild
  if (!info || info.to - info.from !== 6 || state.sliceDoc(info.from, info.to).toLowerCase() !== 'openui' ||
      close?.name !== 'CodeMark' || close.from <= info.to) return null
  const start = state.doc.lineAt(info.to).to + 1
  const end = Math.max(start, state.doc.lineAt(close.from).from - 1)
  return state.sliceDoc(start, Math.min(end, start + maxSource + 1))
}

// Lang also supports executable expressions and state initializers. Inspect its raw AST
// before the runtime resolves references, including repeated trees and cyclic aliases.
export function inspectOpenUI(source, onComponent) {
  if (source.length > maxSource) throw Error('This OpenUI block is too large.')
  const statements = new Map()
  for (const {id, tokens} of split(tokenize(source))) {
    const expr = parseExpression(tokens)
    if (id.startsWith('$') || expr.name === 'Query' || expr.name === 'Mutation')
      throw Error('Mu supports static OpenUI components only.')
    if (statements.has(id)) throw Error('Duplicate assignment: ' + id)
    statements.set(id, expr)
  }
  const active = new Set()
  // A short definition can be reused in thousands of table cells or bar labels.
  let components = 256, nodes = 8192, text = 256 * 1024
  function visit(id) {
    if (active.has(id)) throw Error('Circular reference: ' + id)
    if (!statements.has(id)) throw Error(id === 'root' ? 'Expected a root component.' : 'Unresolved reference: ' + id)
    active.add(id)
    walkAST(statements.get(id), node => {
      if (node.k === 'Str') text -= node.v.length
      if (--nodes < 0 || text < 0) throw Error('This OpenUI block expands to too much data.')
      if (node.k === 'Ref') visit(node.n)
      else if (node.k === 'Comp' && !node.fn) {
        if (!Object.hasOwn(defs, node.name)) throw Error('Unknown component: ' + node.name)
        if (--components < 0) throw Error('This OpenUI block has too many components.')
        onComponent?.(node)
      } else if (!['Str', 'Num', 'Arr'].includes(node.k)) throw Error('Mu supports static OpenUI components only.')
    })
    active.delete(id)
  }
  visit('root')
}

export function parseOpenUI(source) {
  inspectOpenUI(source)
  const {root, meta, stateDeclarations, queryStatements, mutationStatements} = parser.parse(source)
  if (meta.errors.length) throw Error(meta.errors[0].message)
  if (meta.unresolved.length) throw Error('Unresolved reference: ' + meta.unresolved[0])
  if (!root || root.statementId !== 'root' || meta.incomplete) throw Error('Expected a complete root component.')
  if (root.hasDynamicProps || Object.keys(stateDeclarations).length || queryStatements.length || mutationStatements.length)
    throw Error('Mu supports static OpenUI components only.')
  return root
}

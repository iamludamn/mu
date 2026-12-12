import assert from 'node:assert/strict'
import test from 'node:test'
import {markdown, markdownLanguage} from '@codemirror/lang-markdown'
import {ensureSyntaxTree} from '@codemirror/language'
import {EditorState} from '@codemirror/state'
import catalog from '../backend/agui.json' with {type: 'json'}
import {openUISource, parseOpenUI} from './agui-lang.js'
import {openUIExcerpt, renderOpenUI, renderOpenUIPreview} from './agui-render.js'

function sourceOf(doc) {
  const state = EditorState.create({doc, extensions: [markdown({base: markdownLanguage})]})
  const node = ensureSyntaxTree(state, state.doc.length).topNode.getChild('FencedCode')
  return node && openUISource(state, node)
}

// Keep these renderer tests headless. The sync test drives the same controls in Chromium.
function documentStub() {
  return {
    createElement(tag) {
      const el = new EventTarget()
      if (tag === 'table') {
        const doc = this
        el.createTHead = el.createTBody = () => ({
          rows: [],
          insertRow() {
            const row = doc.createElement('tr')
            this.rows.push(row)
            return row
          },
        })
      }
      return Object.assign(el, {
        tag, children: [], dataset: {}, attrs: {},
        style: {setProperty(k, v) { this[k] = v }},
        append(...children) { this.children.push(...children); this.childElementCount = this.children.length },
        setAttribute(k, v) { this.attrs[k] = v },
        focus() { this.focused = true },
      })
    },
  }
}

function descendants(node) {
  return [node, ...node.children.flatMap(descendants)]
}

function values(node) {
  return descendants(node).filter(el => el.tag === 'strong').map(el => el.textContent)
}

test('the MCP catalog examples parse with the same schema as the editor', () => {
  const card = parseOpenUI(sourceOf(catalog.example))
  assert.deepEqual(card.props.children.map(n => n.typeName), ['Heading', 'Table', 'Details'])
  const diagram = parseOpenUI(sourceOf(catalog.diagramExample))
  assert.deepEqual(diagram.props.nodes.map(n => n.props.text), ['Editor', 'Mu server', 'Notebook'])
  assert.equal(diagram.props.edges.length, 2)
  assert.equal(parseOpenUI(catalog.sourceExample).typeName, 'Card')
})

test('only closed top-level OpenUI fences are eligible and the separator is outside the UTF-16 limit', () => {
  const fence = value => '~~~openui\n' + value + '\n~~~'
  const source = 'root = TextContent("' + '🌿'.repeat(8181) + '")'
  assert.equal(source.length, 16384)
  assert.equal(sourceOf(fence(source)), source)
  assert.equal(parseOpenUI(source).typeName, 'TextContent')
  assert.throws(() => parseOpenUI(sourceOf(fence(source + 'x'))), /too large/)
  assert.equal(sourceOf(fence(source + 'xyz')).length, 16385)
  assert.equal(sourceOf('~~~openui\n~~~'), '')
  assert.equal(sourceOf('~~~ OpenUI\nroot = Card([])\n~~~'), 'root = Card([])')
  assert.equal(sourceOf('~~~openui\nroot = Card([])'), null)
  assert.equal(sourceOf('~~~js\nroot = Card([])\n~~~'), null)
  assert.equal(sourceOf('> ~~~openui\n> root = Card([])\n> ~~~'), null)
})

test('incomplete, dynamic and unbounded component trees fail before rendering', () => {
  for (const source of [
    'missing = Heading("No root")', 'root = BadComponent()', 'root = TextContent("unfinished',
    'root = Heading(1)', 'root = Heading("a", "b")', 'root = Heading("a")\nroot = Heading("b")',
    'root = Heading($value)', '$count = 12\nroot = Card([])', 'root = Heading(@Upper("a"))',
    'q = Query("remote", {})\nroot = Card([])', 'm = Mutation("edit", {})\nroot = Card([])',
    'root = Stack([missing])', 'root = Card([item])\nitem = Stack([root])',
    'root = Stack([' + Array(256).fill('label').join(',') + '])\nlabel = Heading("Repeated")',
  ]) assert.throws(() => parseOpenUI(source), undefined, source)
  const aliases = Array.from({length: 30}, (_, i) => 'v' + i + ' = [v' + (i + 1) + ', v' + (i + 1) + ']')
  assert.throws(() => parseOpenUI(['root = Card(v0)', ...aliases, 'v30 = ["x"]'].join('\n')), /too much data/)
  const oversized = 'root = Table([Col("Repeated", [' + Array(64).fill('v').join(',') + '])])\nv = "' + 'x'.repeat(5000) + '"'
  assert.throws(() => parseOpenUI(oversized), /too much data/)
})

test('the dashboard has native progress, data bars and local keyboard-accessible tabs', () => {
  const doc = documentStub()
  let measured = 0
  const [heading, badge, grid, progress, tabs] = renderOpenUI(doc, catalog.sourceExample, () => measured++).children
  assert.equal(heading.textContent, 'Release overview')
  assert.equal(badge.dataset.tone, 'success')
  assert.equal(grid.children.length, 3)
  const meter = progress.children.at(-1)
  assert.deepEqual([meter.tag, meter.value, meter.max, meter.attrs['aria-label']], ['progress', 75, 100, 'Completion'])
  const [strip, activity, notes] = tabs.children
  const [first, next] = strip.children
  assert.equal(first.attrs['aria-controls'], activity.id)
  assert.equal(notes.attrs['aria-labelledby'], next.id)
  const bars = descendants(activity).filter(el => el.className === 'mu-agui-bar')
  assert.deepEqual(bars.map(bar => bar.style['--bar-width']), ['60%', '100%', '40%', '80%', '80%'])
  assert.deepEqual([first.tabIndex, next.tabIndex, activity.hidden, notes.hidden], [0, -1, false, true])
  first.dispatchEvent(Object.assign(new Event('keydown'), {key: 'ArrowLeft'}))
  assert.equal(next.focused, true)
  assert.deepEqual([next.attrs['aria-selected'], activity.hidden, notes.hidden], ['true', true, false])
  first.dispatchEvent(new Event('click'))
  assert.deepEqual([first.attrs['aria-selected'], activity.hidden, notes.hidden, measured], ['true', false, true, 2])
})

test('numeric ranges, component nesting and badge tones are checked before use', () => {
  const doc = documentStub()
  for (const invalid of [
    'Progress("A", 101)', 'Progress("A", -0.5)', 'Progress("A", "50")', 'Progress("A", 1e999)',
    'BarChart("A", ["x", "y"], [1])', 'BarChart("A", ["x"], [-1])', 'BarChart("A", [], [])',
    'Badge("Test", "red")', 'Tabs([])', 'Tabs([Metric("a","1")])', 'Tab("Name", [])', 'Col("x", [])',
  ]) assert.throws(() => renderOpenUI(doc, 'root = ' + invalid), undefined, invalid)
  const empty = renderOpenUI(doc, 'root = BarChart("Zero", ["x"], [0])')
  assert.equal(descendants(empty).find(el => el.className === 'mu-agui-bar').style['--bar-width'], '0%')
})

test('table columns must agree and the cell limit applies across all tables in a block', () => {
  const doc = documentStub()
  assert.throws(() => renderOpenUI(doc, 'root = Table([Col("X", ["1"]), Col("Y", [])])'), /same length/)
  const rows = Array(1024).fill('"v"').join(',')
  const source = 'root = Stack([items, items])\nitems = Table([Col("Value", [' + rows + '])])'
  assert.throws(() => renderOpenUI(doc, source), /too many table cells/)
})

test('untrusted labels remain text and library previews omit interactive controls', () => {
  const doc = documentStub()
  const hostile = '<img src=x onerror=alert(1)>'
  const source = 'root = Heading(' + JSON.stringify(hostile) + ')'
  assert.equal(renderOpenUI(doc, source).textContent, hostile)
  assert.equal(renderOpenUIPreview(doc, source).children[0].textContent, hostile)
  const preview = renderOpenUIPreview(doc, catalog.sourceExample)
  assert.deepEqual(values(preview), ['Release overview', '18', '4', '2'])
  assert.ok(descendants(preview).every(el => ['span', 'strong'].includes(el.tag)))
  assert.equal(preview.children[2].style['--bar-width'], '75%')
  assert.equal(openUIExcerpt(catalog.sourceExample), 'Release overview · Shipped 18 · In review 4 · Planned 2 · 75%')
  assert.equal(openUIExcerpt('root = Unknown()'), '')
  const table = renderOpenUIPreview(doc, sourceOf(catalog.example))
  assert.deepEqual(values(table), ['Release checklist', 'Build', 'Done'])
  const bars = renderOpenUIPreview(doc, 'root = BarChart("Count", ["A", "B"], [1, 2])')
  assert.deepEqual(values(bars), ['Count', '1', '2'])
  assert.equal(renderOpenUIPreview(doc, sourceOf(catalog.diagramExample)).children[1].textContent, 'Editor · Mu server · Notebook')
  assert.equal(renderOpenUIPreview(doc, 'root = Unknown()'), null)
})

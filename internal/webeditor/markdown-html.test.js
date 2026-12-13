import assert from 'node:assert/strict'
import test from 'node:test'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { htmlPreviews } from './markdown-html.js'

function editor(doc) {
  return EditorState.create({ doc, extensions: [markdown({ base: markdownLanguage }), htmlPreviews] })
}

function blocks(state) {
  const result = []
  for (const set of state.facet(EditorView.decorations)) {
    if (typeof set !== 'function') set.between(0, state.doc.length, (from, to, value) => {
      if (value.spec.block) result.push([state.sliceDoc(from, to), value.spec.widget.height])
    })
  }
  return result
}

test('only closed top-level Mu HTML fences render', () => {
  const example = '```mu-html\n<b>One</b>\n```'
  const second = '~~~mu-html height=900\nTwo\n~~~'
  assert.deepEqual(blocks(editor(example + '\n\n' + second)), [[example, 200], [second, 800]])
  for (const doc of [
    example.replace('mu-html', 'html'), example.replace('mu-html', 'css'),
    example.replace('mu-html', 'mu-html-extra'), example.slice(0, -3),
    example.replaceAll(/^/gm, '> '), '````markdown\n' + example + '\n````',
    example.replace('One', 'x'.repeat(65536)), '<b>plain</b>',
  ]) assert.deepEqual(blocks(editor(doc)), [])
})

test('editing reveals only the selected source and preserves the document', () => {
  const first = '```mu-html height=64\nHello\n```'
  const doc = first + '\n\n' + first
  let state = editor(doc)
  const focus = value => state.facet(EditorView.focusChangeEffect).map(f => f(state, value))
  state = state.update({ selection: { anchor: doc.indexOf('Hello') }, effects: focus(true) }).state
  assert.deepEqual(blocks(state), [[first, 64]])
  state = state.update({ effects: focus(false) }).state
  assert.equal(blocks(state).length, 2)
  assert.equal(state.sliceDoc(), doc)
})

test('narrow heights are optional, bounded and part of widget identity', () => {
  function widget(info) {
    const state = editor('```mu-html ' + info + '\nHello\n```')
    for (const set of state.facet(EditorView.decorations)) {
      if (typeof set !== 'function' && set.size) return set.iter().value.spec.widget
    }
  }
  const desktop = widget('height=78')
  const responsive = widget('height=78 narrow=324')
  assert.equal(responsive.height, 78)
  assert.equal(responsive.narrow, 324)
  assert.equal(desktop.eq(responsive), false)
  assert.equal(widget('narrow=900').narrow, 800)
  assert.equal(widget('narrow=10').narrow, 64)
  assert.equal(widget('height=78 narrow=100%'), undefined)
})

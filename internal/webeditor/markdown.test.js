import assert from 'node:assert/strict'
import test from 'node:test'
import { EditorState } from '@codemirror/state'
import { keymap } from '@codemirror/view'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { writingExtensions, formatCJKSpacing } from './markdown-writing.js'
import { tableCommands, insertTable } from './markdown-table.js'

function editor(source) {
  const at = source.indexOf('¦')
  const doc = source.replace('¦', '')
  const view = {
    state: EditorState.create({
      doc,
      selection: { anchor: at < 0 ? doc.length : at },
      extensions: [markdown({ base: markdownLanguage, addKeymap: false }), writingExtensions, tableCommands],
    }),
    dispatch(transaction) {
      view.state = transaction.state ?? view.state.update(transaction).state
    },
    focus() {},
    key(key) {
      return this.state
        .facet(keymap)
        .flat()
        .some((b) => b.key === key && b.run(this))
    },
    text() {
      const s = this.state.selection.main.head
      return this.state.sliceDoc(0, s) + '¦' + this.state.sliceDoc(s)
    },
  }
  return view
}

test('Markdown breaks retain list and quote structure and leave one insertion point', () => {
  for (const [source, key, want] of [
    ['- 河岸', 'Shift-Enter', '- 河岸\n  ¦'],
    ['12. 船', 'Enter', '12. 船\n13. ¦'],
    ['- [x] 完成', 'Enter', '- [x] 完成\n- [ ] ¦'],
    ['- item\n  detail', 'Enter', '- item\n  detail\n- ¦'],
    ['- item\n  ', 'Enter', '- item\n- ¦'],
    ['- ', 'Enter', '- \n- ¦'],
    ['- item\n- ', 'Enter', '- item\n\n¦'],
    ['> quote', 'Enter', '> quote\n> ¦'],
    ['> quote', 'Shift-Enter', '> quote\n> ¦'],
    ['- 前¦后', 'Shift-Enter', '- 前\n  ¦后'],
  ]) {
    const view = editor(source)
    assert.ok(view.key(key), source)
    assert.equal(view.text(), want)
  }
})

test('list indentation moves nested items and their continuation lines together', () => {
  const view = editor('- A\n- B¦\n  Detail\n  - Child\n- D')
  assert.ok(view.key('Tab'))
  assert.equal(view.text(), '- A\n  - B¦\n    Detail\n    - Child\n- D')
  assert.ok(view.key('Shift-Tab'))
  assert.equal(view.text(), '- A\n- B¦\n  Detail\n  - Child\n- D')
  const code = editor('~~~\n- B¦\n~~~')
  assert.equal(code.key('Tab'), false)
})

test('quoted and numbered list indentation respects the parent marker', () => {
  const quoted = editor('> - one\n> - tw¦o\n>   > cited\n> - three')
  assert.ok(quoted.key('Tab'))
  assert.equal(quoted.text(), '> - one\n>   - tw¦o\n>     > cited\n> - three')
  const ordered = editor('12. Parent\n13. Child¦\n14. Next')
  assert.ok(ordered.key('Tab'))
  assert.equal(ordered.text(), '12. Parent\n    1. Child¦\n14. Next')
  assert.ok(ordered.key('Shift-Tab'))
  assert.equal(ordered.text(), '12. Parent\n13. Child¦\n14. Next')
})

test('table navigation traverses editable cells, skips alignment, and appends an editable row', () => {
  const view = editor('intro\n\n')
  insertTable(view)
  assert.equal(view.text(), 'intro\n\n| ¦ |  |\n| --- | --- |\n|  |  |\n\n')
  assert.ok(view.key('Tab'))
  assert.ok(view.key('Enter'))
  assert.ok(view.key('Tab'))
  assert.equal(view.text(), 'intro\n\n|  |  |\n| --- | --- |\n|  |  |\n| ¦ |  |\n\n')
  assert.ok(view.key('Escape'))
  assert.equal(view.text(), 'intro\n\n|  |  |\n| --- | --- |\n|  |  |\n|  |  |\n¦\n')
})

test('Chinese spacing preserves code spans, destinations, and undoable Markdown source', () => {
  const source = '多OS 第3次 `多OS` [多OS](https://中文a.cn)\n\n~~~\n第3次\n~~~'
  const view = editor(source)
  formatCJKSpacing(view)
  assert.equal(view.state.doc.toString(), '多 OS 第 3 次 `多OS` [多 OS](https://中文a.cn)\n\n~~~\n第3次\n~~~')
})

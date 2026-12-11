import assert from 'node:assert/strict';
import test from 'node:test';
import {EditorState} from '@codemirror/state';
import {LineEndings, relativeFile} from './workspace.js';

test('multi-line Unicode edits retain untouched on-disk line endings', () => {
  const raw = '标题\r\n甲乙\n第三行\r尾';
  let state = EditorState.create({doc:raw});
  const endings = new LineEndings(raw);
  assert.equal(endings.stringify(state.doc), raw);
  function edit(changes) {
    const tr = state.update({changes});
    endings.apply(tr);
    state = tr.state;
  }
  edit({from:state.doc.line(2).from + 1, insert:'😀\n新'});
  edit([{from:0, insert:'A'}, {from:state.doc.length, insert:'Z'}]);
  assert.equal(endings.stringify(state.doc), 'A标题\r\n甲😀\n新乙\n第三行\r尾Z');
});

test('relative notebook links resolve within their folder', () => {
  assert.equal(relativeFile('A/B/Note.md', '../Other.md'), 'A/Other.md');
  assert.equal(relativeFile('Note.md', '../../Other.md'), '');
  assert.equal(relativeFile('Note.md', '/tmp/Other.md'), '');
});

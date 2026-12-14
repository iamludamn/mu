import assert from 'node:assert/strict';
import test from 'node:test';
import {EditorState, Transaction} from '@codemirror/state';
import {history, undo, undoDepth} from '@codemirror/commands';
import {remoteUpdate} from './remote.js';
import {LineEndings} from './workspace.js';

test('remote edits preserve backward selections between changes and mixed line endings', () => {
  const state = EditorState.create({doc:'😀abc\n读到这里\n尾', selection:{anchor:10, head:6}});
  const raw = '前言\r\n😃abc\n读到这里\r尾字';
  const tr = state.update(remoteUpdate(state, raw));
  assert.ok(tr.annotation(Transaction.remote));
  assert.equal(new LineEndings(raw).stringify(tr.newDoc), raw);
  const {anchor, head} = tr.newSelection.main;
  assert.equal(anchor, 13);
  assert.equal(head, 9);
  assert.equal(tr.newDoc.sliceString(head, anchor), '读到这里');
  assert.ok(remoteUpdate(tr.state, raw.replace(/\r\n?/g, '\n')).changes.empty);
});

test('undo after a pull only undoes local typing and leaves the remote revision intact', () => {
  let state = EditorState.create({doc:'Text', extensions:[history()]});
  const dispatch = tr => { state = tr.state; };
  dispatch(state.update({changes:{from:4, insert:' local'}, userEvent:'input.type'}));
  dispatch(state.update(remoteUpdate(state, 'Intro\nText local\nEnd')));
  assert.equal(undoDepth(state), 1);
  assert.ok(undo({state, dispatch}));
  assert.equal(state.doc.toString(), 'Intro\nText\nEnd');
  assert.equal(undoDepth(state), 0);
});

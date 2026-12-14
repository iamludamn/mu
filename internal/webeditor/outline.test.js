import test from 'node:test';
import assert from 'node:assert/strict';
import {EditorState} from '@codemirror/state';
import {markdown, markdownLanguage} from '@codemirror/lang-markdown';
import {Outline} from './outline.js';

const long = '正文 **强调** [链接](#a)\n\n'.repeat(12000);
function editor(doc, publish) {
  const view = {state:EditorState.create({doc, extensions:[markdown({base:markdownLanguage})]})};
  const outline = new Outline(view, publish);
  function replace(insert) {
    const tr = view.state.update({changes:{from:0, to:view.state.doc.length, insert}});
    view.state = tr.state;
    outline.update(tr);
  }
  return {outline, replace};
}

test('long initial parse yields, then includes headings beyond the viewport without further edits', async () => {
  const published = [];
  const {outline} = editor('# 开头\n\n' + long + '结尾\n===\n', rows => published.push(rows));
  assert.equal(outline.read(), null);
  const rows = await outline.whenReady();
  assert.deepEqual(rows, [{level:1, line:1, title:'开头'}, {level:1, line:24003, title:'结尾'}]);
  assert.deepEqual(published, [rows]);
  assert.equal(outline.read(), rows);
  outline.destroy();
});

test('in-place updates supersede pending results, including navigation to a heading', async () => {
  const published = [];
  const {outline, replace} = editor(long + '# Old', rows => published.push(rows));
  assert.equal(outline.read(), null);
  const stale = outline.whenReady();
  replace('# Intermediate');
  replace(long + '## New');
  assert.equal(await stale, null);
  assert.deepEqual(await outline.whenReady(), [{level:2, line:24001, title:'New'}]);
  assert.deepEqual(published.filter(Boolean), [outline.rows]);
  replace('ordinary text\n\n```md\n# Not a heading\n```\n');
  assert.deepEqual(await outline.whenReady(), []);
  assert.deepEqual(published.at(-1), []);
  outline.destroy();
});

test('closing a pending editor cannot overwrite the next note', async () => {
  const published = [];
  const {outline, replace} = editor(long + '# Late', rows => published.push(rows));
  assert.equal(outline.read(), null);
  const pending = outline.whenReady();
  outline.destroy();
  assert.equal(await pending, null);
  replace('# After close');
  const next = editor('body', rows => published.push(rows));
  next.replace('# Current');
  assert.deepEqual(await next.outline.whenReady(), [{level:1, line:1, title:'Current'}]);
  assert.deepEqual(published, [next.outline.rows]);
  next.outline.destroy();
});

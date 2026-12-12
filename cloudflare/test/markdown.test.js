import test from 'node:test';
import assert from 'node:assert/strict';
import {appendOpenUI, editMarkdown, sectionRange} from '../src/markdown.js';

test('section reads include subsections and ignore fenced headings', () => {
  const text = '# Plan\r\n```md\r\n# Plan\r\n```\r\n## Detail\r\nA\r\n# Next\r\nB';
  const range = sectionRange(text, 'Plan');
  assert.equal(text.slice(range.start, range.end), text.slice(0, text.indexOf('# Next')));
  assert.equal(editMarkdown(text, {operation: 'replace_section', section: 'Plan', content: 'C'}), '# Plan\r\nC\r\n# Next\r\nB');
  assert.equal(editMarkdown('# Plan', {operation: 'replace_section', section: 'Plan', content: 'C'}), '# Plan\nC');
});

test('precise edits require unique matches, preserve literal replacement text and support empty sections', () => {
  assert.throws(() => sectionRange('# Same\n# Same', 'Same'), /ambiguous/);
  assert.throws(() => editMarkdown('aaa', {operation: 'replace_text', find: 'aa', content: 'X'}), /exactly once/);
  assert.equal(editMarkdown('abc', {operation: 'replace_text', find: 'b', content: '$&'}), 'a$&c');
  assert.equal(editMarkdown('abc', {operation: 'append', content: '\nq'}), 'abc\nq');
  assert.equal(editMarkdown('# A\nx\n# B\ny', {operation: 'replace_section', section: 'A', content: ''}), '# A\n# B\ny');
});

test('OpenUI keeps line endings, respects fence length and counts UTF-16 units', () => {
  const value = '🌐'.repeat((16384 - 'root = Heading("")'.length) / 2);
  const source = 'root = Heading("' + value + '")';
  const prefix = '# Plan\r\n\r\n  ````md\r\n```\r\n';
  assert.throws(() => appendOpenUI(prefix, source), /unfinished/);
  assert.throws(() => appendOpenUI('~~~md\n```', source), /unfinished/);
  const closed = prefix + '`````\r\n';
  assert.equal(appendOpenUI(closed, source), closed + '\r\n```openui\r\n' + source + '\r\n```');
  assert.throws(() => appendOpenUI('', source + ' '), /16384/);
});

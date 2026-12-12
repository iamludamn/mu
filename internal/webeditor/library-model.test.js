import test from 'node:test';
import assert from 'node:assert/strict';
import {dateInfo, libraryCounts, noteInfo, visibleNotes} from './library-model.js';

function entry(Path, text) {
  return {Path, SearchText:text.toLowerCase(), Preview:text.slice(0, 2048)};
}

test('the library finds closed OpenUI and task lists past the preview, excluding code samples', () => {
  const sample = ['````markdown', '```openui', 'root = Heading("sample")', '```', '- [x] example', '````'].join('\n');
  const info = text => noteInfo(entry('Sample.md', text));
  assert.equal(info(sample).type, 'code');
  assert.equal(info(sample).openui, false);
  assert.equal(info(sample).checklist, false);
  assert.equal(info('~~~openui\nroot = Card([])').openui, false);
  assert.equal(noteInfo({Path:'Test.md', Preview:'~~~ OpenUI\nroot = Card([])\n~~~'}).openui, true);
  assert.equal(info('> ```openui\n> root = Card([])\n> ```').openui, false);
  assert.equal(info('```openui-preview\nexample\n```').openui, false);
  assert.equal(info('[]([x]) and [ ] are regular text.').checklist, false);
  const note = info('正文。'.repeat(1024) + '\r\n\r\n' + sample + '\n\n  ~~~ openui\r\nroot = Card([])\r\n~~~~\r\n\r\n1. [X] Done');
  assert.ok(note.openui && note.checklist);
  assert.equal(note.type, 'openui');
  assert.equal(info('- [ ] Collect feedback').type, 'checklist');
  assert.equal(info('| A | B |\n| --- | --- |\n| 1 | 2 |').type, 'table');
});

test('library counts include descendants with exact folder boundaries and overlapping collections', () => {
  const all = [entry('Tests/April/Report.md', '- [x] Done\n\n```openui\nroot = Card([])\n```'),
    entry('Tests/Report.md', 'One'), entry('Tests 2/Report.md', 'Two'), entry('Report.md', '- [ ] Review')];
  const counts = libraryCounts(all);
  assert.deepEqual({ ...counts, folders:Object.fromEntries(counts.folders) },
    {all:4, openui:1, checklist:2, folders:{Tests:2, 'Tests/April':1, 'Tests 2':1}});
  assert.equal(noteInfo(all[3]).folder, '');
  assert.equal(noteInfo(entry(all[0].Path, 'Rewritten')).openui, false);
});

test('time groups use local calendar dates across year boundaries', () => {
  const now = new Date(2026, 0, 1, 0, 2);
  const info = days => dateInfo(new Date(2026, 0, 1 - days, 23, 59), now);
  assert.equal(info(0).group, 'Today');
  assert.equal(info(1).group, 'Yesterday');
  assert.equal(info(1).time, '23:59');
  assert.equal(info(7).group, 'Previous 7 days');
  assert.equal(info(30).group, 'Previous 30 days');
  assert.equal(info(31).group, '2025');
  assert.equal(info(-1).group, 'Future dates');
});

test('search composes with folders, collections and sort without reordering the source catalog', () => {
  const allEntries = [entry('Work/A.md', '多端同步'), entry('Work/B.md', '- [ ] Sync'), entry('Workshops/C.md', 'sync')];
  allEntries.forEach((entry, i) => entry.Modified = new Date(i * 1000).toISOString());
  const results = (options = {}) => visibleNotes({allEntries, query:'', collection:'all', session:{order:1}, ...options});
  assert.deepEqual(results({folder:'Work'}), [allEntries[1], allEntries[0]]);
  assert.deepEqual(results({query:' SYNC ', collection:'checklist'}), [allEntries[1]]);
  assert.deepEqual(results({query:'同步'}), [allEntries[0]]);
  assert.deepEqual(results({query:'work/', session:{order:0}}), [allEntries[0], allEntries[1]]);
  assert.equal(allEntries[0].Path, 'Work/A.md');
});

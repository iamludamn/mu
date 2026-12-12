import test from 'node:test';
import assert from 'node:assert/strict';
import {childFolders, dateInfo, hasRelativeLinks, noteGroups, remapPins, visibleNotes} from './library-model.js';

function entry(Path, text) {
  return {Path, SearchText:text.toLowerCase(), Preview:text.slice(0, 2048)};
}

test('only populated dates get a grid unless the library is empty', () => {
  const now = new Date(2026, 0, 5, 8, 0);
  const yesterday = {Modified:new Date(2026, 0, 4, 14, 30)};
  const today = {Modified:now};
  const future = {Modified:new Date(2026, 0, 6, 13, 0)};
  const groups = entries => noteGroups(entries, true, now);
  assert.deepEqual([...groups([])], [['Today', []]]);
  assert.deepEqual([...groups([yesterday]).keys()], ['Yesterday']);
  assert.deepEqual([...groups([future, today]).keys()], ['Future dates', 'Today']);
  assert.equal(groups([yesterday]).get('Yesterday')[0].stamp, '14:30');
  assert.equal(noteGroups([yesterday], false, now).get('')[0].stamp, '01-04');
  assert.deepEqual(groups([today]).get('Today'), [{entry:today, stamp:'08:00'}]);
});

test('sorting by name puts every note in one untitled group', () => {
  const entries = [{Modified:new Date(2026, 0, 5)}, {Modified:new Date(2025, 10, 21)}];
  const groups = noteGroups(entries, false);
  assert.deepEqual([...groups.keys()], ['']);
  assert.deepEqual(groups.get('').map(row => row.entry), entries);
  assert.deepEqual([...noteGroups([], false)], [['', []]]);
});

test('time groups use local calendar dates across year boundaries', () => {
  const now = new Date(2026, 0, 1, 0, 2);
  const info = days => dateInfo(new Date(2026, 0, 1 - days, 23, 59), now);
  assert.equal(info(0).group, 'Today');
  assert.equal(info(1).group, 'Yesterday');
  assert.equal(info(1).stamp, '23:59');
  assert.equal(info(1).menuStamp, '2025-12-31');
  assert.equal(info(7).group, 'Previous 7 days');
  assert.equal(info(30).group, 'Previous 30 days');
  assert.equal(info(31).group, '2025');
  assert.equal(info(-1).group, 'Future dates');
});

test('search composes with folders and sort without reordering the source catalog', () => {
  const allEntries = [entry('Work/A.md', '多端同步'), entry('Work/B.md', '- [ ] Sync'), entry('Workshops/C.md', 'sync')];
  allEntries.forEach((entry, i) => entry.Modified = new Date(i * 1000).toISOString());
  const results = (options = {}) => visibleNotes({allEntries, query:'', session:{order:1}, ...options});
  assert.deepEqual(results({folder:'Work'}), [allEntries[1], allEntries[0]]);
  assert.deepEqual(results({query:' SYNC ', folder:'Work'}), [allEntries[1]]);
  assert.deepEqual(results({query:'同步'}), [allEntries[0]]);
  assert.deepEqual(results({query:'work/', session:{order:0}}), [allEntries[0], allEntries[1]]);
  assert.equal(allEntries[0].Path, 'Work/A.md');
});

test('browsing shows one level, while search includes nested notes in scope', () => {
  const allEntries = ['A.md', 'Work/B.md', 'Work/Design/C.md', 'Workshop/D.md'].map(path => entry(path, 'draft'));
  const paths = (folder, query = '') => visibleNotes({folder, query, allEntries, session:{order:0}}).map(e => e.Path);
  assert.deepEqual(paths('', '  '), ['A.md']);
  assert.deepEqual(paths('Work'), ['Work/B.md']);
  assert.deepEqual(paths('Work/Design'), ['Work/Design/C.md']);
  assert.deepEqual(paths('Work', 'draft'), ['Work/B.md', 'Work/Design/C.md']);
  assert.equal(paths('', 'draft').length, 4);
});

test('pinning only groups visible notes once and preserves the chosen sort', () => {
  const now = new Date(2026, 0, 5, 8, 0);
  const entries = ['A.md','B.md','C.md'].map(Path => ({Path, Modified:now}));
  const pins = new Set(['C.md','Hidden.md','A.md','Work']);
  for (const byDate of [true, false]) {
    const groups = noteGroups(entries, byDate, now, pins);
    assert.deepEqual([...groups.keys()], ['Pinned', byDate ? 'Today' : '']);
    assert.deepEqual(groups.get('Pinned').map(row => row.entry.Path), ['A.md', 'C.md']);
    assert.equal([...groups.values()].flat().length, 3);
    assert.ok(!noteGroups([entries[1]], byDate, now, pins).has('Pinned'));
  }
});

test('folder counts include descendants and only immediate folders are shown', () => {
  const folders = ['Work', 'Work/Code', 'Work/Code/API', 'Work/Docs', 'Workshop'];
  const allEntries = ['Work/Code/API/Client.md', 'Work/Code/Plan.md', 'Workshop/Test.md', 'Work/Note.md'].map(Path => ({Path}));
  const children = folder => childFolders({folders, folder, allEntries, session:{order:0}}, new Set(['Work/Docs']));
  assert.deepEqual(children('').map(f => [f.name, f.count]), [['Work', 3], ['Workshop', 1]]);
  assert.deepEqual(children('Work'), [
    {path:'Work/Docs', name:'Docs', count:0}, {path:'Work/Code', name:'Code', count:2, cover:allEntries[1]},
  ]);
});

test('the folder cover follows the note order with pinned entries first', () => {
  const entries = ['A/1.md', 'A/B/2.md', 'A/3.md', 'Other/4.md'].map(Path => ({Path}));
  const model = {folders:['A'], folder:'', allEntries:entries, session:{order:0}};
  const cover = (...pins) => childFolders(model, new Set(pins))[0].cover;
  assert.equal(cover(), entries[0]);
  assert.equal(cover('A/3.md', 'A/B/2.md'), entries[2]);
  assert.equal(cover('A/B/2.md'), entries[0]);
  entries.forEach((e,i) => e.Modified = new Date(i*1000).toISOString());
  model.session.order = 1;
  assert.equal(cover(), entries[2]);
  assert.equal(cover('Other/4.md'), entries[2]);
  model.allEntries = [entries[1]];
  assert.equal(cover(), entries[1]);
});

test('moving or removing a folder also updates descendant pins, leaving similar names alone', () => {
  const pins = ['Work', 'Work/Notes/A.md', 'Workshop/B.md'];
  const moved = remapPins(pins, 'Work', 'Archive/Work');
  assert.deepEqual(moved, ['Archive/Work', 'Archive/Work/Notes/A.md', 'Workshop/B.md']);
  assert.deepEqual(remapPins(moved, 'Archive/Work'), ['Workshop/B.md']);
  assert.deepEqual(remapPins(pins, 'Work/Notes/A.md', 'B.md'), ['Work', 'B.md', 'Workshop/B.md']);
  assert.equal(remapPins(pins, 'Other'), pins);
});

test('moves warn for local Markdown destinations, including image references', () => {
  assert.ok(hasRelativeLinks('![preview](assets/diagram.png)'));
  assert.ok(hasRelativeLinks('[doc](<../Design notes.md>)'));
  assert.ok(hasRelativeLinks('![img][1]\n\n[1]: assets/file.png'));
  assert.ok(!hasRelativeLinks('[doc](https://example.org) [jump](#section) ![](data:image/png;base64,xyz)'));
});

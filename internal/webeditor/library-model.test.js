import test from 'node:test';
import assert from 'node:assert/strict';
import {dateInfo, noteGroups, visibleNotes} from './library-model.js';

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

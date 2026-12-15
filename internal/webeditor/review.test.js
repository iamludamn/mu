import test from 'node:test'
import assert from 'node:assert/strict'
import {reviewBlocks} from './review.js'

test('review groups complete changed Markdown blocks and keeps common headings', () => {
  assert.deepEqual(reviewBlocks('# A\n\nold\nline\n\nend', '# A\n\nnew\nline\n\nend'), [
    {common:'# A'}, {before:['old\nline'], after:['new\nline']}, {common:'end'},
  ])
})

test('review preserves whitespace-only changes and empty note snapshots', () => {
  assert.deepEqual(reviewBlocks('A', 'A\n'), [{before:['A'], after:['A\n']}])
  assert.deepEqual(reviewBlocks('', 'A'), [{before:[], after:['A']}])
  assert.deepEqual(reviewBlocks('', ''), [])
})

test('both columns keep complete Markdown blocks, including code indentation and unchanged context', () => {
  const table = '| a | b |\n| --- | --- |\n| 1 | 2 |'
  const code = '    first()\n    second()'
  const blocks = ['# Heading', table, 'Shared', code, 'End']
  const revised = ['# Heading', table.replace('2', '3'), 'Shared', code.replace('first', 'third'), 'End']
  const review = reviewBlocks(blocks.join('\n\n'), revised.join('\n\n'))
  for (const [side, expected] of [['before', blocks], ['after', revised]]) {
    assert.deepEqual(review.flatMap(row => row.common ?? row[side]), expected)
  }
  assert.deepEqual(reviewBlocks('Same', 'Same'), [{common:'Same'}])
  assert.deepEqual(reviewBlocks('Removed', ''), [{before:['Removed'], after:[]}])
})

test('source review preserves Markdown destinations and exact line endings', () => {
  const before = '# A\r\n\r\n[here](old)\r\n', after = '# A\r\n\n[here](new)'
  const review = reviewBlocks(before, after, true)
  for (const [side, expected] of [['before', before], ['after', after]]) {
    assert.equal(review.flatMap(row => row.common ?? row[side]).join(''), expected)
  }
})

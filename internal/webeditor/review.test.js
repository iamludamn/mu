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

import assert from 'node:assert/strict'
import test from 'node:test'
import { unzipSync, strFromU8 } from 'fflate'
import { portableMarkdown } from './portable-markdown.js'

const block = '```mu-html height=78\r\n<p>中文</p>\r\n```'
const fake = async (source, height) => {
  assert.equal(source, '<p>中文</p>\n')
  assert.equal(height, 78)
  return {bytes: Uint8Array.of(123), url:'data:image/png;base64,ew=='}
}

test('portable Markdown preserves mixed newlines, BOM, nested examples and ordinary code', async () => {
  const before = '\uFEFF# 计划\r\n\r\n'
  const between = '\r\n正文😀\n\n````markdown\n' + block + '\n````\n\n```html\n<i>x</i>\n```\r\r'
  const tail = '\n\n' + block.replaceAll(/^/gm, '> ') + '\n\n```mu-html\nunclosed'
  const note = before + block + between + block.replaceAll('```','~~~') + tail
  const result = await portableMarkdown(note, {render:fake})
  assert.equal(result.count, 2)
  const zip = unzipSync(new Uint8Array(await result.archive().arrayBuffer()))
  assert.deepEqual(Object.keys(zip), ['note.md', 'images/mu-1.png', 'images/mu-2.png'])
  assert.deepEqual(zip['images/mu-1.png'], Uint8Array.of(123))
  const relative = before + '![Figure 1](images/mu-1.png)' + between + '![Figure 2](images/mu-2.png)' + tail
  assert.equal(new TextDecoder('utf-8', {ignoreBOM:true}).decode(zip['note.md']), relative)
  assert.equal(result.copy(), relative.replace(/images\/mu-\d.png/g, 'data:image/png;base64,ew=='))
})

test('plain notes survive the same copy and package actions byte for byte', async () => {
  const text = '普通 Markdown\n\n![原图](./images/photo.jpg)\r\n'
  const result = await portableMarkdown(text, {render:fake})
  assert.equal(result.copy(), text)
  assert.equal(strFromU8(unzipSync(new Uint8Array(await result.archive().arrayBuffer()))['note.md']), text)
})

test('a failed image reports the block and line without returning a partial document', async () => {
  await assert.rejects(portableMarkdown(block + '\n\n' + block, {render:async () => {
    throw Error('No visible pixels.')
  }}), /HTML block 1 \(line 1\): No visible pixels/)
})

test('generated assets do not shadow an existing Markdown image', async () => {
  const original = '![原图](images/mu-1.png)\n\n'
  const result = await portableMarkdown(original + block, {render:fake})
  const zip = unzipSync(new Uint8Array(await result.archive().arrayBuffer()))
  assert.equal(strFromU8(zip['note.md']), original + '![Figure 1](images/mu-1-export.png)')
  assert.ok(zip['images/mu-1-export.png'])
})

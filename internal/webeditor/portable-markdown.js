import { Text } from '@codemirror/state'
import { markdownLanguage } from '@codemirror/lang-markdown'
import { zipSync, strToU8 } from 'fflate'
import { cleanHTML, htmlBlocks, previewCSS } from './markdown-html.js'

// Parse the complete snapshot, including blocks outside CodeMirror's viewport.
// Map the normalized parser offsets back to the original, mixed line endings.
function snapshot(raw) {
  const bom = raw.startsWith('\uFEFF') ? 1 : 0
  const starts = [bom]
  for (const match of raw.matchAll(/\r\n?|\n/g)) starts.push(match.index + match[0].length)
  const doc = Text.of(raw.slice(bom).split(/\r\n?|\n/))
  const tree = markdownLanguage.parser.parse(doc.toString())
  return {starts, blocks:htmlBlocks(doc, tree)}
}

export function noteBlocks(raw) {
  return snapshot(raw).blocks
}

export async function portableMarkdown(raw, {render = renderPNG, progress} = {}) {
  const {starts, blocks} = snapshot(raw)
  const parts = [], images = []
  let offset = 0, size = 0
  for (const {start, end, source, height, narrow} of blocks) {
    const n = images.length + 1
    if (n > 100) throw Error('Export up to 100 HTML blocks at once. Split this note and try again.')
    progress?.(n)
    let image
    try { image = await render(source, height, {narrow}) }
    catch (error) { throw Error('HTML block ' + n + ' (line ' + start.number + '): ' + error.message) }
    size += image.bytes.length
    if (size > 32 * 1024 * 1024) throw Error('PNG files exceed 32 MB. Split this note and try again.')
    parts.push(raw.slice(offset, starts[start.number - 1]))
    let path = 'images/mu-' + n + '.png'
    while (raw.includes(path)) path = path.replace('.png', '-export.png')
    images.push({...image, path})
    offset = starts[end.number - 1] + end.length
  }
  parts.push(raw.slice(offset))
  function markdown(inline) {
    return images.map(({alt, path, url}, i) =>
      parts[i] + '![' + (alt || 'Figure ' + (i + 1)) + '](' + (inline ? url : path) + ')').join('') + parts.at(-1)
  }
  return {
    count: images.length,
    copy: () => markdown(true),
    relative: () => markdown(false),
    images,
    archive() {
      const files = {'note.md': strToU8(markdown(false))}
      for (const image of images) files[image.path] = image.bytes
      return new Blob([zipSync(files, {level:0})], {type:'application/zip'})
    },
  }
}

// Use the browser's image-only SVG decoder. Never mount author markup in the
// editor, grant frame access, or fetch a resource to draw the picture.
export async function renderPNG(source, height, {width = 696, minHeight = 0} = {}) {
  const template = cleanHTML(document, source)
  const alt = template.content.querySelector('[aria-label]')?.getAttribute('aria-label')
    ?.replace(/\s+/g, ' ').trim().slice(0, 120).replace(/([\\[\]`*_<>!&])/g, '\\$1')
  const html = document.createElement('html')
  const style = document.createElement('style')
  style.textContent = previewCSS
  const body = document.createElement('body')
  body.append(template.content)
  html.append(style, body)
  const xml = new XMLSerializer().serializeToString(html)
  // Keep desktop line breaks even on phones. Allow paint outside the declared
  // frame so scrolling diagrams and underestimated heights survive the export.
  const maxWidth = 1400, maxHeight = 1600, scale = 2
  // Separate the CSS viewport from the overscan area. This keeps @media
  // rules at the same width as the editor and bounds peak canvas memory.
  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d', {willReadFrequently:true})
  async function paint(w, h, density) {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"
      viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">
      <foreignObject width="${width}" height="${height}" overflow="visible">${xml}</foreignObject></svg>`
    const image = new Image()
    image.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
    await image.decode()
    canvas.width = w * density
    canvas.height = h * density
    ctx.fillStyle = 'white'
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
  }
  await paint(maxWidth, maxHeight, 1)
  const pixels = new Uint32Array(ctx.getImageData(0, 0, canvas.width, canvas.height).data.buffer)
  let right = width, bottom = 0
  for (let i = 0; i < pixels.length; i++) {
    if (pixels[i] === 0xffffffff) continue
    right = Math.max(right, i % canvas.width + 1)
    bottom = Math.floor(i / canvas.width) + 1
  }
  if (!bottom) throw Error('No visible pixels. Check the preview or try another browser.')
  if (right === canvas.width || bottom === canvas.height) throw Error('Image too large. Split the block or reduce its dimensions.')
  await paint(right, Math.max(height, bottom, minHeight), scale)
  const url = canvas.toDataURL('image/png')
  const pixelsWide = canvas.width, pixelsHigh = canvas.height
  canvas.width = 0
  if (!url.startsWith('data:image/png;base64,')) throw Error('PNG encoding failed.')
  const binary = atob(url.split(',')[1])
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return {bytes, url, alt, pixelsWide, pixelsHigh}
}

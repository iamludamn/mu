import { cleanHTML, previewCSS } from '../../webeditor/markdown-html.js'
import { noteBlocks, portableMarkdown, renderPNG } from '../../webeditor/portable-markdown.js'

// Only the fixed skeleton is ever parsed as a document. Import the allowlisted
// nodes into a scriptless, network-denied frame for layout, never the parent.
async function measure(source, width, height) {
  const frame = document.createElement('iframe')
  frame.setAttribute('sandbox', 'allow-same-origin')
  frame.width = width
  frame.height = height
  frame.style.border = '0'
  frame.srcdoc = `<!doctype html><meta http-equiv="Content-Security-Policy"
    content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><body>`
  const loaded = new Promise(resolve => { frame.onload = resolve })
  document.body.append(frame)
  try {
    await loaded
    const doc = frame.contentDocument
    const style = doc.createElement('style')
    style.textContent = previewCSS
    doc.head.append(style)
    doc.body.append(cleanHTML(doc, source).content)
    const root = doc.documentElement
    const contentHeight = Math.ceil(Math.max(doc.body.getBoundingClientRect().bottom,
      ...Array.from(doc.body.children, el => el.getBoundingClientRect().bottom),
      root.scrollHeight > height ? root.scrollHeight : 0))
    const contentWidth = root.scrollWidth
    if (contentHeight >= 1600 || contentWidth >= 1400) throw Error('Layout too large. Split this block.')
    return {width, height, contentWidth, contentHeight,
      overflowX:contentWidth > width, overflowY:contentHeight > height}
  } finally {
    frame.remove()
  }
}

globalThis.exportMu = async ({html, markdown = '', width, height, block, documentMode}) => {
  try {
    let total = 0, count = 0
    async function render(source, normal, {narrow} = {}) {
      if (++count > 8) throw Error('Export up to 8 images together or choose a single block.')
      const h = width <= 480 && narrow ? narrow : normal
      const layout = await measure(source, width, h)
      const image = await renderPNG(source, h, {width, minHeight:layout.contentHeight})
      total += image.bytes.length
      if (total > 4 * 1024 * 1024) throw Error('PNG output exceeds 4 MiB. Choose a smaller preview.')
      return {...image, layout}
    }
    function output({layout, pixelsWide, pixelsHigh, path, url}) {
      return {...layout, pixelsWide, pixelsHigh, path, data:url.split(',')[1]}
    }
    if (documentMode) {
      const result = await portableMarkdown(markdown, {render})
      return {markdown:result.relative(), images:result.images.map(output)}
    }
    if (html) return {images:[output(await render(html, height))]}
    let i = 0
    for (const item of noteBlocks(markdown)) {
      if (++i === block) return {images:[output(await render(item.source, item.height, item))]}
    }
    throw Error('No such block. Found ' + i + ' top-level mu-html blocks.')
  } catch (error) {
    return {error:error.message.slice(0, 240)}
  }
}

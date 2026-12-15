import { previewFrame } from './markdown-html.js'
import { imageURL } from './workspace.js'

function diagram(block) {
  if (!block) return
  const frame = previewFrame(document, block, {readOnly:true})
  if (!frame) return
  frame.loading = 'lazy'
  const box = document.createElement('span')
  box.className = 'mu-review-diagram'
  box.append(frame)
  // Below the smallest intended viewport, scale the whole diagram, including
  // its declared height. The opaque sandbox cannot expose layout to the host.
  box.style.setProperty('--width', block.narrow ? '360px' : '696px')
  box.style.setProperty('--height', block.height + 'px')
  if (block.narrow) box.style.setProperty('--narrow', block.narrow + 'px')
  return box
}

function picture(note, {ref, alt}) {
  // An embedded review has no access to the attachment server.
  if (note == null && !/^data:image\//i.test(ref)) return
  const src = imageURL(note || '', ref)
  // History must never re-fetch a remote image, even through the desktop proxy.
  if (!/^(?:attachment\?|data:image\/)/i.test(src)) return
  const image = document.createElement('img')
  image.alt = alt || ''
  image.loading = 'lazy'
  image.draggable = false
  image.src = src
  return image
}

export function reviewMedia(note, {ref, alt, block}) {
  const media = ref !== undefined ? picture(note, {ref, alt}) : diagram(block)
  const fallback = alt ? alt + '（图片不可用）' : '图片不可用'
  if (media) media.addEventListener('error', () => media.replaceWith(fallback), true)
  return media || fallback
}

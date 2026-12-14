import { Text } from '@codemirror/state'
import { markdownLanguage } from '@codemirror/lang-markdown'
import { highlightCode } from '@lezer/highlight'
import { node } from './controls.js'
import { fencedLanguages, highlighting, isProseQuote } from './markdown.js'
import { htmlBlocks } from './markdown-html.js'
import { reviewTable } from './markdown-table.js'
import { reviewMedia } from './review-media.js'

const inline = {
  StrongEmphasis:'mu-md-strong', Emphasis:'mu-md-em', Strikethrough:'mu-md-strike',
  InlineCode:'mu-md-inline-code mu-md-code-pill', Link:'mu-md-link', Autolink:'mu-md-link', URL:'mu-md-link',
}

function codeBlock(code, language) {
  const box = node('div', 'mu-review-code')
  box.style.setProperty('--mu-code-gutter', String(code.split('\n').length).length + 5 + 'ch')
  let line
  function newline() {
    line = node('div', 'cm-line mu-md-code')
    line.dataset.codeLine = box.childElementCount + 1
    box.append(line)
  }
  newline()
  const parser = fencedLanguages.get(language)?.parser
  if (parser) {
    highlightCode(code, parser.parse(code), highlighting, (text, cls) => {
      line.append(cls ? node('span', cls, text) : text)
    }, newline)
  } else {
    for (const [i, text] of code.split('\n').entries()) {
      if (i) newline()
      line.append(text)
    }
  }
  return box
}

// Static DOM keeps the full review selectable without mounting an editor or
// registering input handlers for every block of both snapshots.
export function reviewBlock(source, note) {
  const text = source.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n')
  const doc = Text.of(text.split('\n'))
  const tree = markdownLanguage.parser.parse(text)
  const state = {doc, sliceDoc:(from, to) => text.slice(from, to)}
  const diagrams = new Map()
  for (const block of htmlBlocks(doc, tree)) diagrams.set(block.start.from, block)
  const raw = part => part ? text.slice(part.from, part.to) : ''

  function content(parent, part) {
    let at = part.from
    for (let child = part.firstChild; child; child = child.nextSibling) {
      if (child.from > at) parent.append(text.slice(at, child.from))
      if (child.name === 'LinkMark' && child.from > part.from && part.name === 'Link') return
      append(parent, child)
      at = child.to
      if (['HeaderMark', 'TaskMarker', 'QuoteMark'].includes(child.name) && /[ \t]/.test(text[at])) at++
    }
    if (at < part.to) parent.append(text.slice(at, part.to))
  }

  function append(parent, part) {
    const name = part.name
    if (name === 'TaskMarker') {
      parent.classList.add('mu-review-task')
      const check = node('input', 'mu-md-task')
      check.type = 'checkbox'
      check.checked = /x/i.test(raw(part))
      check.disabled = true
      parent.append(check)
      return
    }
    if (/Mark$/.test(name)) return
    if (name === 'Image') {
      const ref = raw(part.getChild('URL')).replace(/^<|>$/g, '')
      const alt = raw(part).match(/^!\[([^\]]*)\]/)?.[1]
      parent.append(reviewMedia(note, {ref, alt}))
      return
    }
    if (name === 'FencedCode' || name === 'CodeBlock') {
      const info = raw(part.getChild('CodeInfo'))
      if (part.parent.name === 'Document' && /^mu-html(?:\s|$)/.test(info)) {
        parent.append(reviewMedia(note, {block:diagrams.get(doc.lineAt(part.from).from)}))
      } else {
        parent.append(codeBlock(part.getChildren('CodeText').map(raw).join(''), info.split(/\s/)[0].toLowerCase()))
      }
      return
    }
    if (name === 'Table') { parent.append(reviewTable(state, part)); return }
    if (name === 'HorizontalRule') { parent.append(node('hr')); return }
    if (name === 'HardBreak' || name === 'HTMLTag' && /^<br\s*\/?\s*>$/i.test(raw(part))) {
      parent.append(node('br'))
      return
    }
    if (name === 'Escape') { parent.append(raw(part).slice(1)); return }
    if (name === 'Entity') {
      const decoder = node('textarea')
      decoder.innerHTML = raw(part)
      parent.append(decoder.value)
      return
    }
    if (name === 'HTMLTag') return
    if (name === 'LinkReference') {
      const label = raw(part.getChild('LinkLabel')).slice(1, -1)
      parent.append(node('span', 'mu-md-link', label), ' ', raw(part.getChild('URL')))
      return
    }
    const heading = /^(?:ATX|Setext)Heading([1-6])$/.exec(name)
    if (heading || name === 'Paragraph' || name === 'Task' || inline[name]) {
      const el = heading ? node('h' + heading[1], 'mu-md-h' + heading[1])
        : inline[name] ? node('span', inline[name]) : node('p', 'mu-prose-line')
      parent.append(el)
      content(el, part)
      return
    }
    const tag = {BulletList:'ul', OrderedList:'ol', ListItem:'li', Blockquote:'blockquote'}[name]
    if (tag) {
      const el = node(tag)
      if (tag === 'ol') el.start = parseInt(raw(part.firstChild?.getChild('ListMark')), 10)
      if (tag === 'li' && part.getChild('Task')) el.style.listStyle = 'none'
      if (tag === 'blockquote') el.className = 'cm-line mu-md-quote' + (isProseQuote(part) ? ' mu-quote-prose' : '')
      parent.append(el)
      parent = el
    } else if (name !== 'Document') {
      parent.append(raw(part))
      return
    }
    for (let child = part.firstChild; child; child = child.nextSibling) append(parent, child)
  }
  const box = node('div', 'mu-review-block')
  append(box, tree.topNode)
  return box
}

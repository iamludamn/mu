import {diffArrays} from 'diff'
import {parser, GFM} from '@lezer/markdown'

const markdown = parser.configure(GFM)
function blocks(source) {
  const result = []
  const tree = markdown.parse(source)
  for (let node = tree.topNode.firstChild; node; node = node.nextSibling) {
    // Include indentation before the parser's first token, especially in code blocks.
    const start = node.from ? source.lastIndexOf('\n', node.from - 1) + 1 : 0
    result.push(source.slice(start, node.to))
  }
  return result
}

export function reviewBlocks(before, after, source = false) {
  // The source view keeps line endings and whitespace, even between blocks.
  const split = source ? text => text.split(/(?<=\n)/).filter(Boolean) : blocks
  const changes = diffArrays(split(before), split(after), {maxEditLength: 1500})
  if (!changes) return [{before:[before], after:[after]}]
  if (before !== after && changes.every(part => !part.added && !part.removed)) {
    return [{before: [before], after: [after]}]
  }
  const result = []
  let hunk
  for (const part of changes) {
    if (part.added || part.removed) {
      if (!hunk) { hunk = {before: [], after: []}; result.push(hunk) }
      const side = part.added ? hunk.after : hunk.before
      for (const block of part.value) side.push(block)
    } else {
      hunk = undefined
      for (const common of part.value) result.push({common})
    }
  }
  return result
}

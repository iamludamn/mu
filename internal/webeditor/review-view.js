import { reviewBlock } from './review-markdown.js'
import { reviewBlocks } from './review.js'
import './review.css'

export function reviewView(event, tag, button, note) {
  const box = tag('section', null, 'mu-change-review')
  box.setAttribute('aria-label', '改动审阅')
  box.tabIndex = -1
  const titles = tag('header')
  const scroll = tag('div', null, 'mu-change-scroll')
  const body = tag('div', null, 'mu-changes')
  const actions = tag('footer'), counter = tag('span')
  scroll.append(body)
  box.append(titles, scroll, actions)

  const before = event.before || '', after = event.after || ''
  const available = !!(before || after)
  titles.append(tag('span', before || !available ? '原文' : '原文 · 空文档'),
    tag('span', after || !available ? '新版' : '新版 · 空文档'))
  const hunks = []
  for (const block of reviewBlocks(before, after)) {
    const row = tag('section')
    const common = block.common !== undefined
    if (!common) {
      hunks.push(row)
      if (block.before.length === block.after.length && block.before.length > 1) {
        row.className = 'paired'
        row.style.setProperty('--paired-blocks', block.before.length)
      }
    }
    for (const side of ['before', 'after']) {
      const cell = tag('div')
      const texts = common ? [block.common] : block[side]
      if (!common && texts.length) {
        cell.className = side
        cell.setAttribute('aria-label', side === 'before' ? '删除' : '新增')
      }
      for (const text of texts) cell.append(reviewBlock(text, note))
      row.append(cell)
    }
    body.append(row)
  }
  let index = 0
  function jump(delta) {
    hunks[index]?.classList.remove('active')
    index = Math.max(0, Math.min(hunks.length - 1, index + delta))
    previous.disabled = index === 0
    next.disabled = index >= hunks.length - 1
    if (!hunks.length) {
      counter.textContent = available ? '无改动' : '快照不可用'
      return
    }
    counter.textContent = (index + 1) + ' / ' + hunks.length
    const target = hunks[index]
    target.classList.add('active')
    const offset = Math.max(12, (scroll.clientHeight - target.offsetHeight) / 2)
    const top = target.offsetTop - offset
    const nearby = Math.abs(top - scroll.scrollTop) < scroll.clientHeight * 3
    const animate = delta && nearby && !matchMedia('(prefers-reduced-motion: reduce)').matches
    scroll.scrollTo({top, behavior:animate ? 'smooth' : 'instant'})
  }
  const previous = button('∧', () => jump(-1)), next = button('∨', () => jump(1))
  previous.setAttribute('aria-label', '上一处')
  next.setAttribute('aria-label', '下一处')
  counter.setAttribute('aria-live', 'polite')
  actions.append(counter, previous, next)
  return {box, jump, actions}
}

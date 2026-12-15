import {actionButton, node, trackComposition} from './controls.js'
import {createPickerState} from './mcp-picker-state.js'
import './mcp-picker.css'

function rename(button, name, label = name) {
  button.textContent = name
  button.title = label
  button.setAttribute('aria-label', label)
}

function describe(item) {
  const kind = item.comment ? '批注' : item.quote ? '段落' : item.spaceId ? '草稿' : '笔记'
  const source = item.path || item.spaceId
  const detail = item.comment ? `${item.comment.id} · 版本 ${item.comment.version}`
    : item.quoteStart ? '位置 ' + item.quoteStart : ''
  return [kind, source !== item.label && source, detail].filter(Boolean).join(' · ')
}

export function createPicker({app, data, controls}) {
  const state = createPickerState(app, data, render)
  const {options} = state
  const {multiple, requireTarget} = data
  const element = node('section', 'mu-picker')
  const header = node('header')
  const prompt = node('h2', '', data.prompt || '选择范围')
  header.append(prompt)
  if (controls) header.append(controls)

  let ordering = false
  const hint = node('div', 'mu-picker-hint')
  const search = node('input', 'mu-picker-search')
  search.type = 'search'
  search.placeholder = '搜索标题、路径或内容'
  search.setAttribute('aria-label', '搜索候选项')
  const composing = trackComposition(search)
  search.oninput = event => { if (!composing(event)) filter() }
  search.addEventListener('compositionend', filter)
  search.onkeydown = event => {
    if (composing(event) || event.key !== 'ArrowDown') return
    event.preventDefault()
    list.querySelector('.mu-picker-row:not([hidden]) input')?.focus()
  }

  const list = node('div', 'mu-picker-list')
  list.setAttribute('role', 'group')
  list.setAttribute('aria-label', prompt.textContent)
  const empty = node('div', 'mu-picker-empty', options.length ? '没有匹配项，试试其他关键词。' : '没有可选内容，请重新获取候选项。')
  const rows = new Map(options.map(item => [item.id, makeRow(item)]))
  const status = node('div', 'mu-picker-status')
  status.setAttribute('role', 'status')
  const manual = node('textarea')
  manual.readOnly = true
  manual.setAttribute('aria-label', '复制到对话的选择范围')
  manual.onfocus = () => manual.select()
  const footer = node('footer')
  const count = node('span', 'mu-picker-count')
  count.setAttribute('aria-live', 'polite')
  const order = actionButton('已选', null, () => {
    ordering = !ordering
    render()
    list.scrollTop = 0
    list.querySelector('.mu-picker-row:not([hidden]) input')?.focus()
  })
  order.className = 'mu-picker-order'
  order.setAttribute('aria-live', 'polite')
  const cancel = actionButton('取消', null, () => state.cancel())
  const confirm = actionButton('确认选择', null, () => state.confirm())
  confirm.className = 'mu-picker-confirm'
  footer.append(count, order, cancel, confirm)
  element.append(header, hint, search, list, empty, status, manual, footer)

  function makeRow(item) {
    const {id, label = id, revision, quote} = item
    const row = node('div', 'mu-picker-row')
    const choice = node('label')
    const input = node('input')
    input.type = multiple ? 'checkbox' : 'radio'
    input.name = 'mu-picker-choice'
    input.value = id
    input.onchange = () => {
      const adjacent = row.nextElementSibling || row.previousElementSibling
      state.toggle(id)
      if (!row.isConnected) adjacent?.querySelector('input').focus()
    }
    const info = node('span', 'mu-picker-info')
    const meta = describe(item)
    info.append(node('bdi', '', label), node('small', '', meta))
    if (quote) info.append(node('span', 'mu-picker-quote', quote))
    info.title = [label, meta, quote, revision && '版本 ' + revision].filter(Boolean).join('\n')
    choice.append(input, info)
    const target = actionButton('设为目标', null, () => state.target(id))
    target.className = 'mu-picker-target'
    const up = actionButton('上移 ' + label, 'down', () => move(-1))
    const down = actionButton('下移 ' + label, 'down', () => move(1))
    up.classList.add('mu-picker-up')
    const rank = node('span', 'mu-picker-rank')
    const summary = node('span', 'mu-picker-role')
    row.append(choice, target, summary, up, down, rank)

    function move(delta) {
      state.move(id, delta)
      const preferred = delta < 0 ? up : down
      const button = preferred.disabled ? (delta < 0 ? down : up) : preferred
      button.focus()
      row.scrollIntoView({block:'nearest'})
    }
    function update(index, size, sent) {
      const checked = index >= 0
      const isTarget = state.targetId === id
      input.checked = checked
      input.disabled = input.hidden = sent
      rank.hidden = !checked || !multiple
      rank.textContent = checked ? String(index + 1) : ''
      target.hidden = !checked || !requireTarget || !multiple || sent
      target.setAttribute('aria-pressed', String(isTarget))
      const role = isTarget ? '修改目标' : state.targetId ? '只读参考' : '设为目标'
      rename(target, role, '将' + label + '设为修改目标')
      summary.hidden = !sent || !requireTarget
      summary.textContent = summary.hidden ? '' : role
      input.setAttribute('aria-description', [
        checked && multiple && '第 ' + (index + 1) + ' 项',
        checked && requireTarget && role, '版本 ' + revision,
      ].filter(Boolean).join('，'))
      up.hidden = down.hidden = !ordering || size < 2 || sent
      up.disabled = index <= 0
      down.disabled = index >= size - 1
    }
    return {row, update, text:[info.title, id].join('\n').toLowerCase()}
  }

  function filter() {
    const terms = search.value.toLowerCase().trim().split(/\s+/)
    let matches = 0
    for (const {row, text} of rows.values()) {
      row.hidden = !ordering && !terms.every(term => text.includes(term))
      if (!row.hidden) matches++
    }
    empty.hidden = matches > 0
    list.hidden = !matches
  }

  function render() {
    const {phase, selected, targetId} = state
    const sent = phase === 'sent'
    const cancelled = phase === 'cancelled'
    const size = selected.length
    if (!size) ordering = false
    if (sent) ordering = true
    hint.hidden = sent || cancelled || !options.length
    const purpose = requireTarget
      ? multiple ? '请指定一个修改目标，其余仅作参考' : '请选择修改目标'
      : '只发送选择范围，不改动原文'
    hint.textContent = ordering ? '按下列顺序发送' : (multiple ? '多选' : '单选') + ' · ' + purpose
    if (requireTarget && multiple && targetId) {
      const item = selected.find(item => item.id === targetId)
      hint.textContent = '修改目标 · ' + item.label + (size > 1 ? '（点「只读参考」切换）' : '')
    } else if (ordering && requireTarget && !targetId) hint.textContent = purpose
    search.hidden = options.length < 7 || ordering || cancelled
    search.disabled = !state.editable()
    list.inert = !state.editable() && !sent
    const items = ordering ? selected : options
    const nodes = items.map(item => rows.get(item.id).row)
    if (nodes.length !== list.children.length || nodes.some((row, i) => list.children[i] !== row)) {
      list.replaceChildren(...nodes)
    }
    for (const item of items) rows.get(item.id).update(selected.indexOf(item), size, sent)
    filter()
    if (cancelled) list.hidden = empty.hidden = true
    status.hidden = !state.status
    status.textContent = state.status
    status.classList.toggle('mu-picker-error', phase === 'failed')
    manual.hidden = !state.manual
    manual.value = state.manual
    footer.hidden = sent || cancelled
    order.hidden = !size || (!multiple && options.length < 7)
    count.hidden = !order.hidden
    count.textContent = size ? `已选 ${size} 项` : `共 ${options.length} 项`
    rename(order, ordering ? '返回候选' : `已选 ${size} 项` + (size > 1 ? ' · 排序' : ''))
    order.disabled = cancel.disabled = !state.editable()
    confirm.disabled = !state.ready() || phase === 'manual'
    confirm.hidden = !options.length
    rename(confirm, phase === 'failed' ? '重试' : state.canSend ? '确认选择' : '生成选择文本')
    if (requireTarget && size && !targetId) confirm.title = '请先指定修改目标'
  }

  render()
  return {element, destroy() { state.destroy(); element.remove() }}
}

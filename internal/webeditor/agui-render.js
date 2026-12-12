import {renderDiagram} from './agui-diagram.js'
import {inspectOpenUI, parseOpenUI} from './agui-lang.js'

const tones = ['neutral', 'info', 'success', 'warning', 'danger']
let tabSequence = 0

function element(doc, tag, name, text) {
  const el = doc.createElement(tag)
  if (name) el.className = 'mu-agui-' + name
  if (text !== undefined) el.textContent = text
  return el
}

function check(node) {
  if (node?.type !== 'element' || node.partial || node.hasDynamicProps)
    throw Error('Expected a complete static component.')
}

function progress(doc, {label, percent}) {
  if (!label.trim() || !Number.isFinite(percent) || percent < 0 || percent > 100)
    throw Error('Progress needs a label and a percentage from 0 to 100.')
  const group = element(doc, 'div', 'progress')
  const meter = doc.createElement('progress')
  meter.max = 100
  meter.value = percent
  meter.setAttribute('aria-label', label)
  group.append(element(doc, 'span', '', label), element(doc, 'strong', '', percent + '%'), meter)
  return group
}

function chart(doc, {title, labels, values}) {
  if (!title.trim() || !labels.length || labels.length > 32 || labels.length !== values.length ||
      labels.some(label => !label.trim()) || values.some(value => !Number.isFinite(value) || value < 0))
    throw Error('BarChart needs a title, 1–32 labels and equally many nonnegative numbers.')
  const figure = element(doc, 'figure', 'chart')
  const list = doc.createElement('ul')
  const max = Math.max(...values) || 1
  for (const [i, value] of values.entries()) {
    const row = doc.createElement('li')
    const bar = element(doc, 'span', 'bar')
    bar.style.setProperty('--bar-width', value / max * 100 + '%')
    bar.setAttribute('aria-hidden', 'true')
    row.append(element(doc, 'span', '', labels[i]), bar, element(doc, 'span', '', String(value)))
    list.append(row)
  }
  figure.append(element(doc, 'figcaption', '', title), list)
  return figure
}

function tabs(doc, items, renderChildren, measure) {
  if (!items.length || items.length > 8) throw Error('Tabs needs 1–8 Tab components.')
  const group = element(doc, 'div', 'tabs')
  const strip = element(doc, 'div', 'tablist')
  strip.setAttribute('role', 'tablist')
  strip.setAttribute('aria-label', 'Sections')
  group.append(strip)
  function select(index) {
    for (const [i, {button, panel}] of pairs.entries()) {
      button.setAttribute('aria-selected', String(i === index))
      button.tabIndex = i === index ? 0 : -1
      panel.hidden = i !== index
    }
  }
  const pairs = items.map((item, i) => {
    check(item)
    if (item.typeName !== 'Tab' || !item.props.label.trim()) throw Error('Tabs expects Tab components with labels.')
    const button = element(doc, 'button', '', item.props.label)
    const panel = element(doc, 'div', 'stack')
    button.id = 'mu-agui-tab-' + ++tabSequence
    panel.id = button.id + '-panel'
    button.type = 'button'
    button.setAttribute('role', 'tab')
    button.setAttribute('aria-controls', panel.id)
    panel.setAttribute('role', 'tabpanel')
    panel.setAttribute('aria-labelledby', button.id)
    panel.tabIndex = 0
    renderChildren(panel, item.props.children)
    strip.append(button)
    group.append(panel)
    button.addEventListener('click', () => { select(i); measure() })
    button.addEventListener('keydown', event => {
      if (event.altKey || event.ctrlKey || event.metaKey) return
      const n = items.length
      let next
      if (event.key === 'ArrowRight') next = (i + 1) % n
      else if (event.key === 'ArrowLeft') next = (i + n - 1) % n
      else if (event.key === 'Home') next = 0
      else if (event.key === 'End') next = n - 1
      else return
      event.preventDefault()
      select(next)
      pairs[next].button.focus()
      measure()
    })
    return {button, panel}
  })
  select(0)
  return group
}

export function renderOpenUI(doc, source, measure = () => {}) {
  let cells = 2048
  function table(columns) {
    if (!columns.length) throw Error('Table needs at least one column.')
    const wrapper = element(doc, 'div', 'table')
    const el = doc.createElement('table'), head = el.createTHead().insertRow()
    const body = el.createTBody()
    for (const [index, col] of columns.entries()) {
      check(col)
      if (col.typeName !== 'Col') throw Error('Table expects Col components.')
      const {label, values} = col.props
      cells -= values.length + 1
      if (cells < 0) throw Error('This OpenUI block has too many table cells.')
      if (index && body.rows.length !== values.length) throw Error('Table columns must have the same length.')
      head.append(element(doc, 'th', '', label))
      for (const [row, value] of values.entries())
        (index ? body.rows[row] : body.insertRow()).append(element(doc, 'td', '', value))
    }
    wrapper.append(el)
    return wrapper
  }
  function renderChildren(el, children) {
    for (const child of children) el.append(render(child))
  }
  function render(node) {
    check(node)
    const {typeName, props} = node
    if (typeName === 'Heading') return element(doc, 'h3', '', props.text)
    if (typeName === 'TextContent') return element(doc, 'p', '', props.text)
    if (typeName === 'Diagram') return renderDiagram(doc, props, check)
    if (typeName === 'Table') return table(props.columns)
    if (typeName === 'Progress') return progress(doc, props)
    if (typeName === 'BarChart') return chart(doc, props)
    if (typeName === 'Tabs') return tabs(doc, props.tabs, renderChildren, measure)
    if (typeName === 'Metric') {
      const metric = element(doc, 'div', 'metric')
      metric.append(element(doc, 'span', '', props.label), element(doc, 'strong', '', props.value))
      return metric
    }
    if (typeName === 'Badge') {
      if (!tones.includes(props.tone)) throw Error('Badge tone must be one of: ' + tones.join(', ') + '.')
      const badge = element(doc, 'span', 'badge', props.text)
      badge.dataset.tone = props.tone
      return badge
    }
    if (typeName === 'Details') {
      const details = element(doc, 'details', 'details')
      const body = element(doc, 'div', 'stack')
      renderChildren(body, props.children)
      details.append(element(doc, 'summary', '', props.label), body)
      details.addEventListener('toggle', measure)
      return details
    }
    if (!['Stack', 'Grid', 'Card'].includes(typeName)) throw Error(typeName + ' cannot be used here.')
    const el = element(doc, 'div', typeName.toLowerCase())
    renderChildren(el, props.children)
    return el
  }
  return render(parseOpenUI(source))
}

// Library entries can end mid-block. Recover literal labels and values even
// from a truncated preview, without mounting any interactive components.
function previewData(source) {
  let heading, detail, percent, diagram = false
  const metrics = [], sample = [], labels = []
  try {
    inspectOpenUI(source.slice(0, 2048), ({name, args}) => {
      const label = args[0]?.v, value = args[1]?.v
      if (name === 'Diagram' && !metrics.length && !sample.length) diagram = true
      if (name === 'DiagramNode' && typeof value === 'string') labels.push(value)
      if (typeof label !== 'string') return
      if (['Heading', 'Diagram', 'BarChart'].includes(name)) heading ||= label
      if (['TextContent', 'Details', 'Badge'].includes(name)) detail ||= label
      if (name === 'Col') {
        labels.push(label)
        const first = args[1]?.els?.[0]?.v
        if (typeof first === 'string' && sample.length < 3) sample.push([label, first])
      }
      if (name === 'BarChart' && !sample.length) {
        for (const [i, category] of (args[1]?.els || []).slice(0, 3).entries()) {
          const amount = args[2]?.els?.[i]?.v
          if (typeof category.v === 'string' && Number.isFinite(amount)) sample.push([category.v, String(amount)])
        }
      }
      if (name === 'Progress' && value >= 0 && value <= 100 && Number.isFinite(value)) {
        heading ||= label
        percent ??= value
      }
      if (name === 'Metric' && typeof value === 'string' && metrics.length < 3) metrics.push([label, value])
    })
  } catch {
    if (!heading && !detail && !metrics.length) return null
  }
  return {heading, diagram, detail: labels.slice(0, 4).join(' · ') || detail, metrics: metrics.length ? metrics : sample, percent}
}

// Follow the initial tab and omit hidden disclosures. Only small, complete
// diagrams merit a thumbnail in the card's limited preview space.
function thumbnail(doc, source) {
  function find(node) {
    if (node.typeName === 'Diagram') return node.props
    if (node.typeName === 'Tabs') return find(node.props.tabs[0])
    if (node.typeName === 'Details') return
    for (const child of node.props.children ?? []) {
      const diagram = find(child)
      if (diagram) return diagram
    }
  }
  try {
    const graph = find(parseOpenUI(source))
    if (graph && graph.nodes.length <= 12 && graph.edges.length <= 16) return renderDiagram(doc, graph, check, true)
  } catch { /* Incomplete previews fall back to the node labels. */ }
}

export function renderOpenUIPreview(doc, source) {
  const data = previewData(source)
  if (!data) return null
  const {heading, diagram, detail, metrics, percent} = data
  const preview = element(doc, 'span', 'preview')
  if (heading) preview.append(element(doc, 'strong', '', heading))
  const graph = diagram && source.length <= 2048 && thumbnail(doc, source)
  if (graph) {
    preview.append(graph)
    return preview
  }
  if (metrics.length && !diagram) {
    const row = element(doc, 'span', 'preview-metrics')
    for (const [label, value] of metrics) {
      const item = element(doc, 'span', '', label)
      item.append(element(doc, 'strong', '', value))
      row.append(item)
    }
    preview.append(row)
  } else if (detail) preview.append(element(doc, 'span', '', detail))
  if (percent !== undefined) {
    const bar = element(doc, 'span', 'bar')
    bar.style.setProperty('--bar-width', percent + '%')
    preview.append(bar)
  }
  return preview.childElementCount ? preview : null
}

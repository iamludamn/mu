import {renderDiagram} from './agui-diagram.js'
import {inspectOpenUI, parseOpenUI} from './agui-lang.js'

const tones = ['neutral', 'info', 'success', 'warning', 'danger']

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

// Validate every branch before mounting React, including inactive tabs.
// Keep model data out of DOM attributes and component prop spreads.
export function prepareOpenUI(doc, source) {
  let cells = 2048
  function prepare(node) {
    check(node)
    const {typeName: type, props: p} = node
    switch (type) {
      case 'Heading': case 'TextContent': case 'Metric': break
      case 'Card': case 'Grid': case 'Stack': case 'Details':
        return {type, label: p.label, children: p.children.map(prepare)}
      case 'Diagram':
        return {type, diagram: renderDiagram(doc, p, check)}
      case 'Architecture':
        return {type, ...architecture(p)}
      case 'Badge': case 'Callout':
        if (!tones.includes(p.tone)) throw Error(type + ' tone must be one of: ' + tones.join(', ') + '.')
        break
      case 'Progress':
        if (!p.label.trim() || !Number.isFinite(p.percent) || p.percent < 0 || p.percent > 100)
          throw Error('Progress needs a label and a percentage from 0 to 100.')
        break
      case 'LineChart': case 'BarChart': {
        const {title, labels, values} = p
        const bar = type === 'BarChart'
        if (!title.trim() || labels.length < (bar ? 1 : 2) || labels.length > 32 || labels.length !== values.length ||
            labels.some(label => !label.trim()) || values.some(value => !Number.isFinite(value) || (bar && value < 0)))
          throw Error('Invalid ' + type + ' title, labels or values.')
        return {type, title, data: labels.map((label, i) => ({label, value: values[i]}))}
      }
      case 'Table': {
        if (!p.columns.length) throw Error('Table needs at least one column.')
        const columns = p.columns.map(col => {
          const {label, values} = child(col, 'Col')
          cells -= values.length + 1
          if (cells < 0) throw Error('This OpenUI block has too many table cells.')
          if (values.length !== p.columns[0].props.values.length) throw Error('Table columns must have the same length.')
          return {label, values}
        })
        return {type, columns}
      }
      case 'Tabs':
        if (!p.tabs.length || p.tabs.length > 8) throw Error('Tabs needs 1–8 Tab components.')
        return {type, tabs: p.tabs.map(tab => {
          const {label, children} = child(tab, 'Tab')
          if (!label.trim()) throw Error('Tabs expects tabs with labels.')
          return {label, children: children.map(prepare)}
        })}
      case 'Steps':
        if (!p.items.length || p.items.length > 16) throw Error('Steps needs 1–16 Step components.')
        return {type, items: p.items.map(item => child(item, 'Step'))}
      default: throw Error(type + ' cannot be used here.')
    }
    return {type, ...p}
  }
  return prepare(parseOpenUI(source))
}

function child(node, name) {
  check(node)
  if (node.typeName !== name) throw Error('Expected a ' + name + ' component.')
  return node.props
}

const kinds = ['client', 'api', 'service', 'queue', 'database', 'cache', 'storage', 'worker', 'event', 'monitor', 'security', 'deploy']

function architecture({title, layers, edges}) {
  if (!title.trim() || !layers.length || layers.length > 10 || edges.length > 64)
    throw Error('Architecture needs a title, 1–10 layers and at most 64 edges.')
  const ids = new Set()
  const rows = layers.map(layer => {
    const {label, services} = child(layer, 'Layer')
    if (!label.trim() || label.length > 32 || !services.length || services.length > 5)
      throw Error('Each Layer needs a short label and 1–5 services.')
    return {label, services: services.map(service => {
      const {id, text, kind} = child(service, 'Service')
      if (!id.trim() || ids.has(id) || ids.size >= 32) throw Error('Use up to 32 unique service IDs.')
      if (!text.trim() || text.length > 48 || !kinds.includes(kind)) throw Error('Invalid service name or kind.')
      ids.add(id)
      return {id, text, kind}
    })}
  })
  const links = edges.map(edge => {
    const {from, to, text} = child(edge, 'DiagramEdge')
    if (!ids.has(from) || !ids.has(to) || text.length > 160) throw Error('Invalid architecture connection.')
    return {from, to, text}
  })
  return {title, rows, links}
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
      if ((name === 'DiagramNode' || name === 'Service') && typeof value === 'string') labels.push(value)
      if (typeof label !== 'string') return
      if (['Heading', 'Diagram', 'Architecture', 'Callout', 'Step', 'BarChart', 'LineChart'].includes(name)) heading ||= label
      if (['TextContent', 'Details', 'Badge'].includes(name)) detail ||= label
      if (name === 'Col') {
        labels.push(label)
        const first = args[1]?.els?.[0]?.v
        if (typeof first === 'string' && sample.length < 3) sample.push([label, first])
      }
      if ((name === 'BarChart' || name === 'LineChart') && !sample.length) {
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

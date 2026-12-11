import {graphlib, layout} from '@dagrejs/dagre'

let markerSequence = 0
const svgNS = 'http://www.w3.org/2000/svg'

export function renderDiagram(doc, {title, direction, nodes, edges}, check) {
  if (typeof title !== 'string' || !title.trim() || !['LR', 'TB'].includes(direction))
    throw Error('Diagram needs a title and a direction of LR or TB.')
  if (!Array.isArray(nodes) || !nodes.length || nodes.length > 32 || !Array.isArray(edges) || edges.length > 64)
    throw Error('Diagram needs 1–32 nodes and at most 64 edges.')

  function svg(tag, attrs = {}) {
    const element = doc.createElementNS(svgNS, tag)
    for (const [key, value] of Object.entries(attrs)) element.setAttribute(key, String(value))
    return element
  }

  const font = 'system-ui, sans-serif'
  const measure = doc.createElement('canvas').getContext('2d')
  function label(value, size) {
    if (typeof value !== 'string' || value.length > 160) throw Error('Diagram labels must be strings of at most 160 characters.')
    measure.font = size + 'px ' + font
    const lines = []
    for (const paragraph of value.split('\n')) {
      let line = ''
      for (const char of paragraph) {
        if (line && measure.measureText(line + char).width > 170) { lines.push(line); line = '' }
        line += char
      }
      lines.push(line)
    }
    return {lines, size, width: Math.max(...lines.map(l => measure.measureText(l).width)), height: lines.length * (size + 4)}
  }

  const graph = new graphlib.Graph({multigraph: true})
  graph.setGraph({rankdir: direction, ranksep: 30, nodesep: 18, marginx: 8, marginy: 8})
  // Internal identifiers keep user-supplied names separate from Graphlib's keys.
  const ids = new Map()
  for (const node of nodes) {
    check(node)
    const {id, text} = node.props
    if (node.typeName !== 'DiagramNode' || typeof id !== 'string' || !id.trim() || ids.has(id))
      throw Error('Each DiagramNode needs a unique nonempty id.')
    if (typeof text !== 'string' || !text.trim()) throw Error('Each DiagramNode needs a label.')
    const caption = label(text, 15)
    const key = 'node' + ids.size
    ids.set(id, key)
    graph.setNode(key, {caption, width: Math.max(66, caption.width + 28), height: caption.height + 20})
  }
  for (const [i, edge] of edges.entries()) {
    check(edge)
    const {from, to, text} = edge.props
    if (edge.typeName !== 'DiagramEdge' || !ids.has(from) || !ids.has(to))
      throw Error('Each DiagramEdge must connect two declared node ids.')
    const caption = label(text, 12)
    graph.setEdge(ids.get(from), ids.get(to), {caption, width: text ? caption.width + 8 : 0,
      height: text ? caption.height + 4 : 0, labelpos: 'c'}, 'edge' + i)
  }
  layout(graph)

  const {width, height} = graph.graph()
  const canvas = svg('svg', {viewBox: '0 0 ' + width + ' ' + height, width, height, role: 'img', 'aria-label': title})
  const description = svg('desc')
  description.textContent = edges.map(({props: {from, to, text}}) =>
    [graph.node(ids.get(from)).caption.lines.join(''), text, graph.node(ids.get(to)).caption.lines.join('')].filter(Boolean).join(' → ')).join('\n')
  canvas.append(description)
  const markerID = 'mu-diagram-arrow-' + ++markerSequence
  const marker = svg('marker', {id: markerID, viewBox: '0 0 8 8', refX: 8, refY: 4, markerWidth: 7, markerHeight: 7, orient: 'auto'})
  marker.append(svg('path', {d: 'M0 0 L8 4 L0 8 Z', fill: '#737c89'}))
  const defs = svg('defs')
  defs.append(marker)
  canvas.append(defs)

  function drawLabel({lines, size}, x, y, isEdge) {
    const el = svg('text', {'text-anchor': 'middle', 'font-family': font, 'font-size': size, class: isEdge ? 'mu-edge-label' : 'mu-node-label'})
    for (const [i, line] of lines.entries()) {
      const span = svg('tspan', {x, y: y + (i - (lines.length - 1) / 2) * (size + 4) + size * .34})
      span.textContent = line
      el.append(span)
    }
    canvas.append(el)
  }
  for (const key of graph.edges()) {
    const {points} = graph.edge(key)
    canvas.append(svg('polyline', {points: points.map(p => [p.x, p.y].join(',')).join(' '),
      fill: 'none', stroke: '#737c89', 'stroke-width': 1.5, 'stroke-linejoin': 'round', 'marker-end': 'url(#' + markerID + ')'}))
  }
  for (const key of graph.edges()) {
    const edge = graph.edge(key)
    if (edge.width) drawLabel(edge.caption, edge.x, edge.y, true)
  }
  for (const key of graph.nodes()) {
    const n = graph.node(key)
    canvas.append(svg('rect', {x: n.x - n.width / 2, y: n.y - n.height / 2, width: n.width, height: n.height, rx: 7, class: 'mu-diagram-node'}))
    drawLabel(n.caption, n.x, n.y, false)
  }
  const container = doc.createElement('div')
  container.className = 'mu-agui-diagram'
  container.append(canvas)
  return container
}

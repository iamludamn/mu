import React, {useId, useState} from 'react'
import {Activity, ArrowLeftRight, Boxes, Cable, CircleCheck, Database, HardDrive, Layers,
  ListTree, Monitor, Server, ShieldCheck, Waypoints, ZoomIn, ZoomOut} from 'lucide-react'

const icons = {
  client: Monitor, api: Cable, service: Server, queue: ListTree, database: Database,
  cache: Layers, storage: HardDrive, worker: Boxes, event: Waypoints,
  monitor: Activity, security: ShieldCheck, deploy: CircleCheck,
}

const pitch = 118, nodeHeight = 64, start = 122, margin = 26

// Keep explicit layer order. Reserve the gaps between rows and side gutters
// for long links so they never run underneath another service.
function layout(rows) {
  const count = Math.max(3, ...rows.map(row => row.services.length))
  const width = start + count * 149 + margin
  const nodes = new Map()
  rows.forEach(({services}, row) => {
    const step = (width - start - margin) / services.length
    services.forEach((service, index) => {
      const x = start + (index + .5) * step
      const y = (row + .5) * pitch
      nodes.set(service.id, {...service, row, column: index, x, y, width: Math.min(196, step - 14)})
    })
  })
  return {nodes, width, height: pitch * rows.length}
}

function route(a, b, width, index, reverse) {
  const delta = b.row - a.row
  const sign = Math.sign(delta) || (a.x < b.x ? 1 : -1)
  const y1 = a.y + sign * nodeHeight / 2
  const y2 = b.y - sign * nodeHeight / 2
  if (Math.abs(delta) === 1) {
    const mid = (y1 + y2) / 2
    return `M${a.x} ${y1} C${a.x} ${mid} ${b.x} ${mid} ${b.x} ${y2}`
  }
  if (!delta) {
    if (Math.abs(a.column - b.column) === 1) {
      const y = a.y + (reverse ? sign * 7 : 0)
      return `M${a.x + sign * a.width / 2} ${y} H${b.x - sign * b.width / 2}`
    }
    const y = y1 + sign * (12 + index % 3 * 5)
    const end = a === b ? a.x + 24 : b.x
    return `M${a.x} ${y1} Q${a.x} ${y} ${a.x + 9 * sign} ${y}
      H${end - 9 * sign} Q${end} ${y} ${end} ${y1}`
  }
  const left = a.x + b.x < width + start - margin
  const offset = index % 4 * 5
  const lane = left ? start - 17 + offset : width - 7 - offset
  const side = left ? -1 : 1
  const x1 = a.x + side * 16, x2 = b.x + side * 16
  const turn1 = y1 + sign * (17 + offset), turn2 = y2 - sign * (17 + offset)
  const bend = lane - side * 10
  return `M${x1} ${y1} Q${x1} ${turn1} ${x1 + side * 10} ${turn1}
    H${bend} Q${lane} ${turn1} ${lane} ${turn1 + sign * 10}
    V${turn2 - sign * 10} Q${lane} ${turn2} ${bend} ${turn2}
    H${x2 + side * 10} Q${x2} ${turn2} ${x2} ${y2}`
}

export function Architecture({graph: {title, rows, links}, measure}) {
  const [active, select] = useState(null)
  const [zoom, setZoom] = useState(false)
  const marker = useId()
  const {nodes, width, height} = layout(rows)
  const focus = nodes.get(active)
  const adjacent = links.filter(link => link.from === active || link.to === active)
  const related = new Set(adjacent.flatMap(link => [link.from, link.to]))
  const zoomLabel = zoom ? 'Fit diagram' : 'Zoom in'
  const Zoom = zoom ? ZoomOut : ZoomIn
  function choose(id) { select(id === active ? null : id); measure() }
  return <section className="mu-architecture" aria-label={title} onKeyDown={e => {
    if (e.key === 'Escape' && active) { e.stopPropagation(); choose(null) }
  }}>
    <div className="mu-arch-header">
      <strong>{title}</strong>
      <span><Boxes size={15}/>{nodes.size}</span>
      <span><ArrowLeftRight size={15}/>{links.length}</span>
      <button type="button" title={zoomLabel} aria-label={zoomLabel}
        onClick={() => { setZoom(!zoom); measure() }}><Zoom size={17}/></button>
    </div>
    <div className="mu-arch-scroll">
      <svg className="mu-arch-map" viewBox={'0 0 ' + width + ' ' + height}
        style={{minWidth: (zoom ? width * 1.25 : Math.min(600, width * .8)) + 'px'}} role="group" aria-label={title}>
        <defs>
          <marker id={marker} viewBox="0 0 8 8" refX="8" refY="4" markerWidth="5" markerHeight="5" orient="auto">
            <path d="M0 0L8 4L0 8Z" fill="context-stroke"/>
          </marker>
        </defs>
        {rows.map(({label}, i) =>
          <g className="mu-arch-row" key={i} data-layer={i % 6}>
            <rect x="2" y={i * pitch + 10} width={width - 4} height={pitch - 20} rx="14"/>
            <foreignObject x="14" y={i * pitch + 10} width="85" height={pitch - 20}>
              <div className="mu-arch-layer" title={label}><span>{String(i + 1).padStart(2, '0')}</span><b>{label}</b></div>
            </foreignObject>
          </g>)}
        {links.map((link, i) => {
          const a = nodes.get(link.from), b = nodes.get(link.to)
          const reverse = links.some(other => other.from === b.id && other.to === a.id)
          return <path key={i} className="mu-arch-wire" data-layer={a.row % 6}
            data-state={!focus ? 'normal' : adjacent.includes(link) ? 'active' : 'dim'}
            d={route(a, b, width, i, reverse)} markerEnd={'url(#' + marker + ')'}>
            <title>{[a.text, link.text, b.text].filter(Boolean).join(' → ')}</title>
          </path>
        })}
        {Array.from(nodes.values(), n => {
          const Icon = icons[n.kind]
          const show = !focus || n === focus || related.has(n.id)
          const labels = adjacent.filter(link => link.text && (link.from === n.id || link.to === n.id))
            .map(link => (link.from === active ? '→ ' : '← ') + link.text)
          const detail = n !== focus && labels.join(' · ')
          return <foreignObject key={n.id} x={n.x - n.width / 2} y={n.y - nodeHeight / 2}
            width={n.width} height={nodeHeight} data-layer={n.row % 6}>
            <button type="button" className="mu-arch-service" aria-pressed={n === focus}
              data-dim={!show} title={detail ? n.text + ' · ' + detail : n.text}
              aria-label={n.text} onClick={() => choose(n.id)}>
              <Icon size={19} strokeWidth={1.8}/>
              <span>{n.text}{detail && <small>{detail}</small>}</span>
            </button>
          </foreignObject>
        })}
      </svg>
    </div>
    {focus && <div className="mu-arch-relations" aria-live="polite">
      <strong>{focus.text}</strong>
      {adjacent.map(({from, to, text}, i) => {
        const next = from === focus.id ? to : from
        return <button key={i} type="button" onClick={() => choose(next)}>
          <span>{from === focus.id ? '→' : '←'} {nodes.get(next).text}</span><span>{text}</span>
        </button>
      })}
    </div>}
  </section>
}

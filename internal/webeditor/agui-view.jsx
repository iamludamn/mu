import React from 'react'
import {createRoot} from 'react-dom/client'
import {flushSync} from 'react-dom'
import {Card} from '@openuidev/react-ui/Card'
import {Tag} from '@openuidev/react-ui/Tag'
import {Tabs, TabsList, TabsTrigger, TabsContent} from '@openuidev/react-ui/Tabs'
import {MetricIndicatorWithStrikethrough as Metric} from '@openuidev/react-ui/MetricIndicator'
import {Table, TableHeader, TableBody, TableRow, TableHead, TableCell} from '@openuidev/react-ui/Table'
import {HorizontalBarChart} from '@openuidev/react-ui/Charts/BarChart'
import {LineChart} from '@openuidev/react-ui/Charts/LineChart'
import {Callout} from '@openuidev/react-ui/Callout'
import {Steps, StepsItem} from '@openuidev/react-ui/Steps'
import {prepareOpenUI} from './agui-render.js'
import {Architecture} from './agui-architecture.jsx'
import '@openuidev/react-ui/defaults.css'
import '@openuidev/react-ui/styles/card.css'
import '@openuidev/react-ui/styles/tag.css'
import '@openuidev/react-ui/styles/charts.css'
import '@openuidev/react-ui/styles/iconButton.css'
import '@openuidev/react-ui/styles/tabs.css'
import '@openuidev/react-ui/styles/metricIndicator.css'
import '@openuidev/react-ui/styles/table.css'
import '@openuidev/react-ui/styles/callout.css'
import '@openuidev/react-ui/styles/steps.css'

function DataTable({columns}) {
  return <Table containerClassName="mu-agui-table">
    <TableHeader><TableRow>
      {columns.map(({label}, i) => <TableHead key={i} scope="col">{label}</TableHead>)}
    </TableRow></TableHeader>
    <TableBody>{columns[0].values.map((_, row) => <TableRow key={row}>
      {columns.map(({values}, col) => <TableCell key={col}>{values[row]}</TableCell>)}
    </TableRow>)}</TableBody>
  </Table>
}

function Block({node, measure}) {
  const children = items => items.map((item, i) => <Block node={item} key={i} measure={measure}/>)
  switch (node.type) {
    case 'Stack': case 'Grid':
      return <div className={'mu-agui-' + node.type.toLowerCase()}>{children(node.children)}</div>
    case 'Card':
      return <Card width="full" className="mu-agui-card">{children(node.children)}</Card>
    case 'Heading': return <h3>{node.text}</h3>
    case 'TextContent': return <p>{node.text}</p>
    case 'Badge': return <Tag className="mu-agui-badge" text={node.text} variant={node.tone}/>
    case 'Metric': return <Metric className="mu-agui-metric" value={node.value} subtext={node.label}/>
    case 'Callout': return <Callout title={node.title} description={node.description} variant={node.tone}/>
    case 'Steps':
      return <Steps>{node.items.map(({title, details}, i) => <StepsItem key={i} title={title} details={details}/>)}</Steps>
    case 'Table': return <DataTable columns={node.columns}/>
    case 'Diagram': return <div ref={el => { if (el) el.replaceChildren(node.diagram) }}/>
    case 'Architecture': return <Architecture graph={node} measure={measure}/>
    case 'Progress':
      return <div className="mu-agui-progress">
        <span>{node.label}</span><strong>{node.percent}%</strong>
        <progress aria-label={node.label} value={node.percent} max="100"/>
      </div>
    case 'LineChart': case 'BarChart': {
      const bar = node.type === 'BarChart'
      const points = node.data.map(({label, value}) => label + ' · ' + value)
      const options = {categoryKey: 'label', legend: false, customPalette: ['#485bcc'],
        isAnimationActive: !matchMedia('(prefers-reduced-motion: reduce)').matches}
      return <figure className="mu-agui-chart">
        <figcaption>{node.title}</figcaption>
        <div role="group" aria-label={points.join(', ')}>
          {bar ? <HorizontalBarChart {...options} height={Math.min(400, Math.max(128, 46 + 56 * points.length))}
            data={node.data.map(({value}, i) => ({label: points[i], value}))}/>
            : <LineChart {...options} data={node.data} height={200} variant="linear" showDots/>}
        </div>
      </figure>
    }
    case 'Details':
      return <details className="mu-agui-details" onToggle={measure}>
        <summary>{node.label}</summary><div className="mu-agui-stack">{children(node.children)}</div>
      </details>
    case 'Tabs':
      return <Tabs defaultValue="0" onValueChange={measure}>
        <TabsList aria-label="Sections">
          {node.tabs.map(({label}, i) => <TabsTrigger key={i} value={String(i)} text={label}/>)}
        </TabsList>
        {node.tabs.map((tab, i) => <TabsContent key={i} value={String(i)}>
          {children(tab.children)}
        </TabsContent>)}
      </Tabs>
  }
}

// CodeMirror measures the block immediately after toDOM. Commit synchronously,
// then release Radix observers and event handlers when the widget leaves view.
export function mountOpenUI(el, source, measure) {
  const node = prepareOpenUI(el.ownerDocument, source)
  const root = createRoot(el)
  flushSync(() => root.render(<Block node={node} measure={measure}/>))
  return () => root.unmount()
}

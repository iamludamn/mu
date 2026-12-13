// Document patterns use native text and list semantics, including when an
// agent's record of an event or tool call is read outside the originating app.
export const blockTheme = `
@layer mu {
  .flow, .columns { display: grid; gap: var(--gap, 16px); align-items: start }
  .columns { grid-template-columns: repeat(var(--cols, 2), minmax(0, 1fr)) }
  :is(.flow, .columns) > * { min-width: 0; margin: 0 }
  .callout {
    padding: 2px 14px; border-left: 2px solid var(--accent);
    font-size: 14px; line-height: 24px;
  }
  .callout > header { color: var(--ink); font-weight: 600 }
  .facts, .metrics, .bars, .entries, .trace, .conversation, .steps, .timeline, .sources, .tree {
    padding: 0; margin: 0; list-style: none; font-size: 14px; line-height: 22px;
  }
  :is(.facts, .metrics, .bars) :is(dt, dd) { margin: 0; min-width: 0 }
  .facts > div, .trace > li, .conversation > li {
    display: grid; grid-template-columns: var(--key, 24%) minmax(0, 1fr);
    gap: 12px; padding: 8px 0; border-bottom: 1px solid var(--border);
  }
  .facts dd { text-wrap: pretty }
  .identifier {
    display: block; font: 13px/21px ui-monospace, Menlo, monospace;
    white-space: pre-wrap; overflow-wrap: anywhere; text-wrap: balance;
  }
  .facts dt, .trace time, .conversation > li > b { color: var(--muted-foreground); font-weight: 400 }
  .metrics {
    display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr);
    border-block: 1px solid var(--border); padding: 12px 0;
  }
  .metrics > div { padding-inline: 16px }
  .metrics > div + div { border-left: 1px solid var(--border) }
  .metrics > div:first-child { padding-left: 0 }
  .metrics > div:last-child { padding-right: 0 }
  .metrics dt, .metrics small { display: block; font: 400 13px/22px system-ui; color: var(--muted-foreground) }
  .metrics dd { font-size: 22px; line-height: 32px; color: var(--ink); font-weight: 600 }
  .bars > div {
    display: grid; grid-template-columns: var(--key, 25%) 1fr var(--value, 5em);
    align-items: center; gap: 12px; padding-block: 6px;
  }
  .bars dd { text-align: right }
  .bars dd:has(progress) { display: flex; align-items: center }
  .bars progress { height: 6px; min-width: 0 }
  .entries > li, .sources > li { padding: 8px 0; border-bottom: 1px solid var(--border) }
  .entries header { display: flex; gap: 4px 12px; flex-wrap: wrap; justify-content: space-between; align-items: baseline }
  .facts dd > small, :is(.entries, .steps, .timeline, .sources, .trace) small {
    display: block; color: var(--muted-foreground); font-size: 13px; text-wrap: pretty;
  }
  .steps, .sources { counter-reset: item }
  :is(.steps, .timeline, .sources) > li { position: relative; padding-left: 32px }
  :is(.steps, .timeline) > li:not(:last-child) { padding-bottom: 14px }
  :is(.steps, .sources) > li::before {
    counter-increment: item; content: counter(item);
    position: absolute; left: 0; width: 22px; text-align: center;
    color: var(--muted-foreground); font-size: 12px;
  }
  .steps > li::before { border: 1px solid var(--outline); border-radius: 50%; line-height: 20px }
  .sources > li::before { content: "[" counter(item) "]" }
  .timeline > li { padding-left: 22px }
  .timeline > li::before {
    content: ""; position: absolute; left: 1px; top: 7px;
    width: 9px; height: 9px; border: 1px solid var(--accent); border-radius: 50%;
  }
  .timeline > li:not(:last-child)::after {
    content: ""; position: absolute; left: 5px; top: 16px; bottom: -7px; border-left: 1px solid var(--outline);
  }
  .timeline time { margin-right: 12px; color: var(--muted-foreground); font-size: 13px }
  .tree ul { list-style: none; padding: 0 0 0 18px; margin-left: 6px }
  .tree li { position: relative; line-height: 26px }
  .tree ul > li::before {
    content: ""; position: absolute; left: -18px; top: -13px; width: 13px; height: 26px;
    border-left: 1px solid var(--outline); border-bottom: 1px solid var(--outline);
  }
  .tree ul > li:not(:last-child)::after {
    content: ""; position: absolute; left: -18px; top: 13px; bottom: 13px; border-left: 1px solid var(--outline);
  }
  .formula { text-align: center; padding-block: 12px; font: 19px/30px Georgia, serif }
  .formula small { display: block; font: 13px/22px system-ui }
  .changes { display: grid; gap: 6px; font-size: 14px; line-height: 22px }
  .changes > * { padding-left: 20px; position: relative }
  .changes > *::before { position: absolute; left: 0; content: "+" }
  .changes > s { color: var(--muted-foreground) }
  .changes > s::before { content: "−" }
  @media (max-width: 480px) {
    .columns { grid-template-columns: minmax(0, 1fr) }
    .metrics > div { padding-inline: 8px }
    .metrics dd { font-size: 18px; line-height: 28px }
    .bars > div { gap: 8px }
    .trace > li { grid-template-columns: var(--key, 5em) minmax(0, 1fr) }
  }
}
`

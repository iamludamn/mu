// These defaults live only inside sandboxed frames. An unlayered author rule,
// even a type selector, wins over every rule in this layer.
export const htmlTheme = `
@layer mu {
  :root {
    color-scheme: only light;
    --foreground: #202020;
    --muted-foreground: #696969;
    --muted: #f5f5f5;
    --border: #e4e4e4;
    --accent: #242424;
    --radius: 12px;
  }
  * { box-sizing: border-box }
  body {
    margin: 0;
    color: var(--foreground);
    font: 14px/1.5 system-ui, sans-serif;
    overflow-wrap: anywhere;
    font-variant-numeric: tabular-nums;
  }
  h1, h2, h3, h4, h5, h6, p, ul, ol, dl, figure, pre { margin: 0 }
  h1, h2, h3, h4, h5, h6 { font-size: 16px; line-height: 1.4; font-weight: 600; letter-spacing: -.02em }
  h1 { font-size: 20px }
  :is(p, ul, ol, dl, pre) + :is(p, ul, ol, dl, pre) { margin-top: .75em }
  ul, ol { padding-left: 1.5em }
  .muted, small, figcaption, caption { color: var(--muted-foreground) }
  hr { margin: 16px 0; border: 0; border-top: 1px solid var(--border) }
  code, kbd { font: .9em ui-monospace, monospace; background: var(--muted); border-radius: 4px; padding: 2px 4px }
  pre { white-space: pre-wrap }
  .card {
    background: white;
    padding: 22px 24px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: 0 1px 2px #00000008;
  }
  .card > header, .card > footer {
    display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px;
  }
  .card > :where(header, h1, h2, h3) + p { margin-top: 5px }
  .card > :is(table, footer, progress) { margin-top: 20px }
  .badge {
    display: inline-flex; align-items: center; gap: 6px; vertical-align: middle;
    border: 1px solid transparent; border-radius: 7px; padding: 1px 8px;
    font-size: 12px; font-weight: 500; line-height: 18px;
    background: var(--muted);
  }
  .badge.outline { border-color: var(--border); background: transparent }
  .badge.success { color: #166447; background: #eaf7ef }
  .badge.success::before { content: ""; width: 6px; height: 6px; background: #239563; border-radius: 50% }
  progress {
    display: block; width: 100%; height: 7px; appearance: none;
    border: 0; border-radius: 6px; overflow: hidden; background: var(--muted); accent-color: var(--accent);
  }
  progress::-webkit-progress-bar { background: var(--muted) }
  progress::-webkit-progress-value { background: var(--accent); border-radius: 6px }
  progress::-moz-progress-bar { background: var(--accent); border-radius: 6px }
  table {
    width: 100%; border-spacing: 0; border: 1px solid var(--border);
    border-radius: var(--radius); overflow: hidden; text-align: left;
  }
  th, td { padding: 10px 16px }
  th { font-weight: 500 }
  thead { background: #fafafa; color: var(--muted-foreground); font-size: 13px }
  tr + tr > *, thead + tbody > tr:first-child > *, tfoot > tr > * { border-top: 1px solid var(--border) }
  tbody tr:hover { background: #fafafa }
  caption { caption-side: bottom; padding-top: 8px }
  @media (max-width: 480px) {
    .card { padding: 16px }
    th, td { padding: 10px 7px; font-size: 13px }
    .badge { padding-inline: 6px; gap: 4px }
  }
}
`

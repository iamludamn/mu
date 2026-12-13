// Frame-local typography follows markdown.css. Keep the defaults in a layer so
// an ordinary author rule, even a type selector, wins without !important.
export const htmlTheme = `
@layer mu {
  :root {
    color-scheme: only light;
    --foreground: #393939;
    --ink: #1e1e1e;
    --muted-foreground: #686868;
    --muted: #f5f5f5;
    --border: #e3e3e3;
    --outline: #c2c2c2;
    --accent: #393939;
    --radius: 3px;
  }
  *, *::before, *::after { box-sizing: border-box }
  body {
    margin: 0;
    color: var(--foreground);
    font: 15.5px/28px -apple-system, BlinkMacSystemFont, "PingFang SC", sans-serif;
    overflow-wrap: anywhere;
    font-variant-numeric: tabular-nums;
  }
  h1, h2, h3, h4, h5, h6, p, ul, ol, dl, figure, pre { margin: 0 }
  h1, h2, h3, h4, h5, h6, strong { color: var(--ink); font-weight: 700 }
  h1 { font-size: 22px; line-height: 32px }
  h2 { font-size: 18.5px }
  h3 { font-size: 16.5px }
  h4, h5, h6 { font-size: 15.5px }
  :is(p, ul, ol, dl, pre) + :is(p, ul, ol, dl, pre) { margin-top: 8px }
  ul, ol { padding-left: 1.5em }
  .muted, small, figcaption, caption { color: var(--muted-foreground) }
  figcaption, caption { font-size: 13px; line-height: 22px; margin-top: 8px }
  hr { margin: 14px 0; border: 0; border-top: 1px solid var(--border) }
  code, kbd { font: 13.5px/1.5 ui-monospace, Menlo, monospace }
  pre { white-space: pre-wrap }
  .card { padding: 14px 18px; border: 1px solid var(--border); border-radius: var(--radius) }
  .card > header, .card > footer {
    display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px;
  }
  .card > :is(table, footer, progress) { margin-top: 12px }
  .badge {
    display: inline-flex; align-items: center; gap: 5px; vertical-align: middle;
    border: 1px solid var(--outline); border-radius: var(--radius); padding: 0 6px;
    font-size: 12px; line-height: 18px;
  }
  .badge.success::before { content: "✓"; color: var(--accent) }
  progress {
    display: block; width: 100%; height: 4px; appearance: none;
    border: 0; background: var(--muted); accent-color: var(--accent);
  }
  progress::-webkit-progress-bar { background: var(--muted) }
  progress::-webkit-progress-value { background: var(--accent) }
  progress::-moz-progress-bar { background: var(--accent) }
  table {
    width: 100%; border-collapse: collapse; text-align: left;
    color: var(--ink); font-size: 14px; line-height: 22px;
  }
  th, td { border: 1px solid var(--border); padding: 8px 12px }
  th { font-weight: 700 }
  caption { caption-side: bottom }
  @media (max-width: 480px) {
    .card { padding: 12px }
    th, td { padding-inline: 6px }
    .badge { padding-inline: 4px }
  }
}
`

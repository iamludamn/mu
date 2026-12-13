// A row uses two tracks per node and one per edge. Authors can replace the
// grid, place items explicitly or nest rows without coordinates in the note.
export const umlTheme = `
@layer mu {
  .uml, .sequence {
    --line: #686868;
    --node-border: var(--outline);
    --node-pad: 12px;
    --label-size: 13px;
    font-size: 14px;
    line-height: 22px;
  }
  .uml {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
    align-items: center;
  }
  .uml :is(.entity, .component), .sequence .actors > * {
    border: 1px solid var(--node-border);
    border-radius: var(--radius);
    text-align: center;
    color: var(--ink);
  }
  .uml :is(.entity, .component) { grid-column: span 2 }
  .uml .entity > header, .uml .component > header { padding: 8px var(--node-pad); font-weight: 700 }
  .uml .entity > section {
    padding: 6px var(--node-pad); text-align: left;
    border-top: 1px solid var(--border); color: var(--foreground);
  }
  .uml .entity small, .uml .component small {
    display: block; font-size: 12px; line-height: 18px; font-weight: 400;
  }
  .uml .component { position: relative; padding: 14px 8px }
  .uml .component > header { padding: 0 16px }
  .uml .component > small { margin-top: 4px }
  .uml .component::before, .uml .component::after {
    content: ""; position: absolute; border: 1px solid var(--line);
  }
  .uml .component::before { right: 8px; top: 8px; width: 12px; height: 15px }
  .uml .component::after {
    right: 15px; top: 11px; width: 8px; height: 4px; background: white;
    box-shadow: 0 5px 0 -1px white, 0 5px var(--line);
  }

  /* The shaft stops at the base of the marker. Hollow heads stay transparent. */
  :where(.uml, .sequence) .edge {
    --head: polygon(12% 5%, 100% 50%, 12% 95%, 6% 85%, 78% 50%, 6% 15%);
    --trim: 2px;
    --stroke: solid;
    --reverse: 0;
    --start: calc(var(--reverse) * var(--trim));
    --end: calc((1 - var(--reverse)) * var(--trim));
    position: relative; text-align: center;
    font-size: var(--label-size); line-height: 20px;
    color: var(--foreground);
  }
  :where(.uml, .sequence) .edge::before, :where(.uml, .sequence) .edge::after { content: ""; position: absolute; top: 50% }
  :where(.uml, .sequence) .edge::before {
    left: var(--start); right: var(--end);
    border-top: 1px var(--stroke) var(--line);
  }
  :where(.uml, .sequence) .edge::after {
    width: 12px; height: 12px; background: var(--line); clip-path: var(--head);
    left: calc((100% - 12px) * (1 - var(--reverse)));
    transform: translateY(-5.5px) scaleX(calc(1 - 2 * var(--reverse)));
  }
  :where(.uml, .sequence) .edge.back { --reverse: 1 }
  :where(.uml, .sequence) .edge.plain { --trim: 0px; --head: inset(50%) }
  :where(.uml, .sequence) .edge:is(.dashed, .dependency, .realization, .reply) { --stroke: dashed }
  :where(.uml, .sequence) .edge.call { --trim: 12px; --head: polygon(0 5%, 100% 50%, 0 95%) }
  :where(.uml, .sequence) .edge:is(.inheritance, .realization) {
    --trim: 12px;
    --head: polygon(evenodd, 0 0, 100% 50%, 0 100%, 0 0, 10% 16%, 10% 84%, 79% 50%, 10% 16%);
  }
  :where(.uml, .sequence) .edge.composition { --trim: 12px; --head: polygon(0 50%, 50% 9%, 100% 50%, 50% 91%) }
  :where(.uml, .sequence) .edge.aggregation {
    --trim: 12px;
    --head: polygon(evenodd, 0 50%, 50% 9%, 100% 50%, 50% 91%, 0 50%, 15% 50%, 50% 79%, 85% 50%, 50% 21%, 15% 50%);
  }
  .uml .edge > span { position: absolute; inset: auto 3px calc(50% + 4px) }
  .uml .edge > small { position: absolute; top: calc(50% + 5px); font-size: 12px }
  .uml .edge > small:first-of-type { left: 6px }
  .uml .edge > small:last-of-type { right: 6px }

  /* Lifelines and messages use the same column centres. The message endpoints
     are 1-based participant numbers, including right-to-left return trips. */
  .sequence { --lanes: 3; min-width: calc(100px * var(--lanes)); overflow: hidden; padding-bottom: 14px }
  .sequence .actors { display: grid; grid-template-columns: repeat(var(--lanes), minmax(0, 1fr)) }
  .sequence .actors > * {
    position: relative; padding: 7px 4px; margin-inline: 6%;
    font-weight: 600; line-height: 22px;
  }
  .sequence .actors > *::after {
    content: ""; position: absolute; left: 50%; top: calc(100% + 1px);
    height: 100vh; border-left: 1px dashed var(--outline);
  }
  .sequence .edge {
    --reverse: clamp(0, var(--from) - var(--to), 1);
    margin-left: calc(100% * (min(var(--from), var(--to)) - .5) / var(--lanes));
    margin-right: calc(100% * (1 - (max(var(--from), var(--to)) - .5) / var(--lanes)));
    margin-top: 12px; padding-bottom: 5px;
  }
  .sequence .edge::before, .sequence .edge::after { top: 100% }
  .sequence .edge > span { position: relative; padding: 0 4px; background: white }
  @media (max-width: 480px) {
    .uml, .sequence { --node-pad: 7px; font-size: 13px; --label-size: 12px }
    .uml:not(.stack) { min-width: 300px }
    .sequence .actors > * { margin-inline: 3%; padding-inline: 2px }
    .uml.stack { grid-auto-flow: row; justify-items: center; grid-template-columns: 1fr }
    .uml.stack > :is(.entity, .component) { grid-column: auto; width: 100% }
    .uml.stack > .edge { width: 100%; min-height: 48px; display: grid; align-items: center }
    .uml.stack > .edge::before {
      inset: var(--start) auto var(--end) 50%;
      border: 0; border-left: 1px var(--stroke) var(--line);
    }
    .uml.stack > .edge::after {
      left: 50%; top: calc((100% - 12px) * (1 - var(--reverse)));
      transform: translateX(-5.5px) rotate(90deg) scaleX(calc(1 - 2 * var(--reverse)));
    }
    .uml.stack > .edge > span { position: static; margin: 0 0 0 50%; padding: 4px 12px; text-align: left }
    .uml.stack > .edge > small { inset: 2px calc(50% + 10px) auto auto }
    .uml.stack > .edge > small:last-of-type { top: auto; bottom: 2px }
  }
}
`

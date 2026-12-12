// Measure before replacing the grid. Only visible cards participate, so the
// number of moving layers stays small even in a large notebook.
function visibleCards(notes) {
  const bounds = notes.getBoundingClientRect();
  const cards = [];
  for (const card of notes.querySelectorAll(".mu-folder, .mu-card")) {
    const rect = card.getBoundingClientRect();
    if (rect.top >= Math.min(innerHeight, bounds.bottom) || cards.length === 16) break;
    if (rect.bottom > Math.max(0, bounds.top)) cards.push({card, rect});
  }
  return cards;
}

function stack(cards, path) {
  return cards.find(({card}) => card.querySelector(".mu-folder-open")?.getAttribute("aria-label") === path);
}

export function folderMotion(body, notes, newNote) {
  let layer;
  const running = new Set();
  function cancel() {
    for (const animation of running) animation.cancel();
    running.clear();
    layer?.remove();
    layer = null;
  }

  function play(element, frames, duration, delay = 0) {
    const animation = element.animate(frames, {
      duration, delay, fill:layer.contains(element) ? "both" : "backwards", easing:"cubic-bezier(.2,.75,.25,1)",
    });
    running.add(animation);
    animation.addEventListener("finish", () => running.delete(animation));
    return animation;
  }

  function prepare(from, to) {
    const opening = !from || to.startsWith(from + "/");
    const closing = !to || from.startsWith(to + "/");
    if (!opening && !closing) return;
    const old = visibleCards(notes);
    const source = opening && stack(old, to);
    if (opening && !source) return;
    const label = opening ? source.card.querySelector(".mu-folder-name") : body.querySelector(".mu-current-name");
    if (!label) return;
    const start = label.getBoundingClientRect();
    const create = newNote.getBoundingClientRect();

    return () => {
      const current = visibleCards(notes);
      // When jumping back several levels, land on the visible ancestor.
      const prefix = to ? to + "/" : "";
      const target = opening ? source : stack(current, prefix + from.slice(prefix.length).split("/")[0]);
      if (!target) return;
      const origin = target.rect;
      const zoom = body.currentCSSZoom || 1;
      const flight = document.createElement("div");
      layer = flight;
      flight.className = "mu-flight";
      flight.inert = true;
      body.append(flight);
      const bounds = flight.getBoundingClientRect();
      const offset = (a, b) => `translate(${(a.left - b.left) / zoom}px,${(a.top - b.top) / zoom}px)`;
      const drift = (rect, i) => `${offset(origin, rect)} rotate(${[0,-4,4][i % 3]}deg) scale(.97)`;
      const fade = [{opacity:0}, {opacity:1}];
      const duration = opening ? 330 : 280;
      const destination = opening ? body.querySelector(".mu-current-name") : target.card.querySelector(".mu-folder-name");
      const end = destination.getBoundingClientRect();
      const createEnd = newNote.getBoundingClientRect();

      // Reuse outgoing cards. The inert layer cannot take focus, intercept
      // clicks or change the scroll extent. Fade separately from movement
      // so overlapping pages remain opaque for most of their travel.
      old.forEach(({card, rect}, i) => {
        Object.assign(card.style, {
          left:(rect.left - bounds.left) / zoom + "px", top:(rect.top - bounds.top) / zoom + "px",
          width:rect.width / zoom + "px", height:rect.height / zoom + "px",
        });
        flight.append(card);
        if (opening) {
          if (card === source.card) {
            play(card, [{transform:"none"}, {transform:"translateY(-8px) scale(1.04)"}], 140);
            play(card, [{opacity:1}, {opacity:0}], 40, 30);
          } else play(card, [{opacity:1}, {opacity:0}], 100);
        } else {
          card.style.zIndex = old.length - i;
          const delay = Math.min(i, 5) * 7;
          play(card, [{transform:"none"}, {transform:drift(rect, i)}], 225, delay);
          play(card, [{opacity:1}, {opacity:0}], 60, 135 + delay);
        }
      });
      current.forEach(({card, rect}, i) => {
        if (opening) {
          const delay = 40 + Math.min(i, 5) * 10;
          play(card, [{transform:drift(rect, i), zIndex:current.length - i},
            {transform:"none", zIndex:current.length - i}], 280, delay);
          play(card, fade, 40);
        } else if (card === target.card) {
          play(card, [{opacity:0, transform:"scale(.94)"}, {opacity:1, transform:"none"}], 170, 110);
        } else play(card, fade, 165, 100);
      });
      if (create.bottom > bounds.top && createEnd.bottom > bounds.top) {
        play(newNote, [{transform:offset(create, createEnd)}, {transform:"none"}], duration);
      } else play(newNote, fade, 140, 80);
      for (const heading of notes.querySelectorAll(".mu-date-heading")) play(heading, fade, 150, 75);

      // Carry the folder name between the stack caption and the breadcrumb.
      if (label.textContent === destination.textContent && start.top < bounds.bottom && end.top < bounds.bottom &&
          start.bottom > bounds.top && end.bottom > bounds.top) {
        label.style.visibility = "hidden";
        const title = document.createElement("strong");
        title.className = "mu-flying-name";
        title.textContent = label.textContent;
        flight.append(title);
        const at = rect => ({transform:offset(rect, bounds), width:rect.width / zoom + "px"});
        play(title, [at(start), at(end)], duration);
        play(destination, [{opacity:0}, {opacity:1}], 45, duration - 45);
      }
      play(flight, [{opacity:1}, {opacity:0}], 45, duration - 45).onfinish = () => {
        flight.remove();
        if (layer === flight) layer = null;
      };
      return true;
    };
  }
  return {prepare, cancel};
}

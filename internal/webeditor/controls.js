const marks = {
  expand: "M14 4h6v6M20 4l-7 7M10 20H4v-6M4 20l7-7",
  collapse: "M20 4l-7 7m0-6v6h6M4 20l7-7m0 6v-6H5",
  pip: "M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2ZM11 11h7v6h-7z",
  comment: "M5 4h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H10l-5 4v-4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2ZM8 9h8M8 13h5",
  send: "M3 11 21 3 14 21 10 14 3 11ZM10 14 21 3",
  code: "m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16",
  eye: "M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z",
  pin: "M8 3h8M9 3l-1 9-3 3v1h14v-1l-3-3-1-9M12 16v6",
  folder: "M2.5 6a2 2 0 0 1 2-2H9l3 3h7.5a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-15a2 2 0 0 1-2-2ZM3 10h18",
  newFolder: "M2 6a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2ZM12 10.5v6m-3-3h6",
  trash: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15m-8 4v7m4-7v7",
  export: "M12 15V3m-5 5 5-5 5 5M4 13v6a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6",
  plus: "M12 4v16M4 12h16", back: "m15 5-7 7 7 7",
  copy: "M10 13a4 4 0 0 0 6 .5l3-3a4 4 0 0 0-5.7-5.7l-1.7 1.7M14 11a4 4 0 0 0-6-.5l-3 3a4 4 0 0 0 5.7 5.7l1.7-1.7",
  down: "m6 10 6 6 6-6", close: "m6 6 12 12M6 18 18 6", check: "m4 12 5 5L20 6",
  timeline: "M5.5 5h13a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM14 5v14", search: "M15 15l5 5M16 10a6 6 0 1 1-12 0 6 6 0 0 1 12 0",
  browser: "M5 3.75h14A2.75 2.75 0 0 1 21.75 6.5v11A2.75 2.75 0 0 1 19 20.25H5a2.75 2.75 0 0 1-2.75-2.75v-11A2.75 2.75 0 0 1 5 3.75ZM2.25 9.75h19.5M6 6.75h.1M9.5 6.75h.1",
  cloud: "M6.5 18a4.5 4.5 0 0 1-.2-9 6 6 0 0 1 11.6 1A4 4 0 0 1 18 18Z",
  sort: "M3 5h11M3 11h8M3 17h5M17.5 5v14M14 15.5l3.5 3.5 3.5-3.5",
  keyboard: "M4 3h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2ZM6 7h.1M10 7h.1M14 7h.1M18 7h.1M8 11h8m-7 7 3 3 3-3",
  document: "M6 3h8l4 4v14H6zM14 3v5h4M9 12h6M9 16h5",
  compose: "M12 6H6a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-6M10 15l1-4 7.6-7.6a1.4 1.4 0 0 1 2 2L13 12.9z",
  home: "m3 10 9-7 9 7M5 9v11h5v-6h4v6h5V9", outline: "M4.5 5.5v13M9 6.5h11M12 12h6.5M9 17.5h8.5",
  more: "M5 11a1 1 0 1 0 .01 0M12 11a1 1 0 1 0 .01 0M19 11a1 1 0 1 0 .01 0",
  settings: "M4 7h4m4 0h8M4 12h10m4 0h2M4 17h6m4 0h6M12 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0M18 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0M14 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0",
};
const apple = /Mac|iPhone|iPad/.test(navigator.platform);
export const shortcut = key => (apple ? "⌘" : "Ctrl+") + key;
// A candidate-confirmation key can arrive without isComposing. Track
// composition events with listeners, even on hosts without oncomposition*.
export function trackComposition(field) {
  let active = false;
  field.addEventListener("compositionstart", () => { active = true; });
  field.addEventListener("compositionend", () => { active = false; });
  return event => active || !!event?.isComposing || event?.keyCode === 229;
}
export function node(tag, className = "", text = "") {
  const result = document.createElement(tag);
  if (className) result.className = className;
  if (text) result.textContent = text;
  return result;
}
export function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", marks[name]);
  svg.append(path);
  return svg;
}
export function actionButton(label, image, onClick) {
  const button = node("button", image ? "mu-icon-button" : "");
  button.type = "button";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.append(image ? icon(image) : document.createTextNode(label));
  if (onClick) button.addEventListener("click", onClick);
  return button;
}
export function browserButton(run) {
  const button = actionButton("Open in browser", "browser", () => run("openBrowser"));
  button.classList.add("mu-open-browser");
  button.title += " (" + shortcut("⇧B") + ")";
  return button;
}

export function noteTitle(entry) {
  return entry.Title || entry.IndexedTitle || entry.Path.split("/").at(-1).replace(/\.md$/i, "");
}

export function duplicateTitles(entries) {
  const names = new Set(), duplicates = new Set();
  for (const entry of entries) {
    const title = noteTitle(entry);
    if (names.has(title)) duplicates.add(title);
    names.add(title);
  }
  return duplicates;
}

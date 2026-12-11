import { GFM, parser } from "@lezer/markdown";
import wordmark from "../../assets/wordmark.svg";
import "./shell.css";

const marks = {
  plus: "M12 4v16M4 12h16", back: "m15 5-7 7 7 7",
  copy: "M10 13a4 4 0 0 0 6 .5l3-3a4 4 0 0 0-5.7-5.7l-1.7 1.7M14 11a4 4 0 0 0-6-.5l-3 3a4 4 0 0 0 5.7 5.7l1.7-1.7",
  down: "m6 10 6 6 6-6", close: "m6 6 12 12M6 18 18 6", check: "m4 12 5 5L20 6",
  timeline: "M5.5 5h13a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM14 5v14", search: "M15 15l5 5M16 10a6 6 0 1 1-12 0 6 6 0 0 1 12 0",
  cloud: "M6.5 18a4.5 4.5 0 0 1-.2-9 6 6 0 0 1 11.6 1A4 4 0 0 1 18 18Z",
  sort: "M4 6h11M4 11h8M4 16h5m9-9v13m-3-3 3 3 3-3",
  filter: "M3 4.5h18L14 13v6l-4 2v-8z", file: "M5 3h9l6 6v11a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM14 3v6h6",
  document: "M6 3h8l4 4v14H6zM14 3v5h4M9 12h6M9 16h5",
  compose: "M12 6H6a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-6M10 15l1-4 7.6-7.6a1.4 1.4 0 0 1 2 2L13 12.9z",
  home: "m3 10 9-7 9 7M5 9v11h5v-6h4v6h5V9", outline: "M4.5 5.5v13M9 6.5h11M12 12h6.5M9 17.5h8.5",
  grid: "M3.5 3.5H10V10H3.5zM14 3.5h6.5V10H14zM3.5 14H10v6.5H3.5zM14 14h6.5v6.5H14z",
  list: "M8.5 6h12m-12 6h12m-12 6h12M3.5 6h.5m-.5 6h.5m-.5 6h.5",
  more: "M5 11a1 1 0 1 0 .01 0M12 11a1 1 0 1 0 .01 0M19 11a1 1 0 1 0 .01 0",
  settings: "M4 7h4m4 0h8M4 12h10m4 0h2M4 17h6m4 0h6M12 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0M18 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0M14 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0",
};
const sounds = ["Off", "Thocky", "Creamy", "Tactile"];
const zoomFactors = [.75, .8, .9, 1, 1.1, 1.25, 1.5, 1.75, 2];
const apple = /Mac|iPhone|iPad/.test(navigator.platform);
const shortcut = key => (apple ? "⌘" : "Ctrl+") + key;
const markdown = parser.configure(GFM);

function node(tag, className = "", text = "") {
  const result = document.createElement(tag);
  if (className) result.className = className;
  if (text) result.textContent = text;
  return result;
}
function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", marks[name]);
  svg.append(path);
  return svg;
}
function actionButton(label, image, onClick) {
  const button = node("button", image ? "mu-icon-button" : "");
  button.type = "button";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.append(image ? icon(image) : document.createTextNode(label));
  if (onClick) button.addEventListener("click", onClick);
  return button;
}
function noteTitle(entry) {
  return entry.Title || entry.IndexedTitle || entry.Path.split("/").at(-1).replace(/\.md$/i, "");
}
function dateInfo(raw) {
  const date = new Date(raw);
  if (!Number.isFinite(+date)) return { group: "", stamp: "" };
  const now = new Date();
  const day = d => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  const days = (day(now) - day(date)) / 86400000;
  const time = [date.getHours(), date.getMinutes()].map(x => String(x).padStart(2, "0")).join(":");
  const monthDay = [date.getMonth() + 1, date.getDate()].map(x => String(x).padStart(2, "0")).join("-");
  const sameYear = date.getFullYear() === now.getFullYear();
  return {
    group: days < 0 ? "Future dates" : days === 0 ? "Today" : days === 1 ? "Yesterday" :
      days <= 7 ? "Previous 7 days" : days <= 30 ? "Previous 30 days" :
      sameYear ? date.toLocaleString("en", { month: "long" }) : String(date.getFullYear()),
    menuStamp: days === 0 ? time : sameYear ? monthDay : date.getFullYear() + "-" + monthDay,
    stamp: days === 0 ? time : days === 1 ? "Yesterday " + time : sameYear ? monthDay : date.getFullYear() + "-" + monthDay,
  };
}

const previewTags = { Paragraph: "p", Emphasis: "em", StrongEmphasis: "strong", Strikethrough: "del",
  InlineCode: "code", BulletList: "ul", OrderedList: "ol", ListItem: "li", Blockquote: "blockquote",
  Table: "table", TableHeader: "tr", TableRow: "tr", TableCell: "td", HorizontalRule: "hr", HardBreak: "br" };

function renderPreview(parent, entry, imageURL) {
  const source = entry.Preview;
  function append(container, part) {
    const text = source.slice(part.from, part.to);
    if (part.name === "Image") {
      const label = text.match(/^!\[([^\]]*)\]/)?.[1] || "";
      const url = part.getChild("URL");
      const dest = url && source.slice(url.from, url.to);
      if (imageURL && dest && !/^(?:[a-z]+:|\/|\\)/i.test(dest)) {
        const picture = node("img");
        picture.alt = label;
        container.append(picture);
        Promise.resolve().then(() => imageURL(entry.Path, dest)).then(src => {
          if (src && picture.isConnected) picture.src = src;
        }).catch(() => {});
      } else container.append(label);
      return;
    }
    if (part.name === "FencedCode" || part.name === "CodeBlock") {
      const code = part.getChild("CodeText");
      container.append(node("pre", "", code ? source.slice(code.from, code.to) : text.replace(/^```[^\n]*|\n?```$/g, "")));
      return;
    }
    if (part.name === "TaskMarker") {
      const marker = node("span", "mu-preview-check");
      container.classList.add("mu-preview-task");
      if (text.toLowerCase() === "[x]") marker.append(icon("check"));
      container.append(marker);
      return;
    }
    if (/Mark$|^URL$|^LinkTitle$|^TableDelimiter$|^HTML/.test(part.name)) return;
    const tag = /^ATXHeading|^SetextHeading/.test(part.name) ? "h4" : previewTags[part.name];
    const element = tag ? node(tag) : container;
    if (tag) container.append(element);
    if (tag === "hr" || tag === "br") return;
    let pos = part.from;
    for (let child = part.firstChild; child; child = child.nextSibling) {
      if (child.from > pos) element.append(source.slice(pos, child.from));
      append(element, child);
      pos = child.to;
    }
    if (pos < part.to) element.append(source.slice(pos, part.to));
  }
  append(parent, markdown.parse(source).topNode);
}

export function createShell(root, actions) {
  root.classList.add("mu-app");
  let model = { home: true, entries: [], session: {} };
  let popup = null;
  let modal = null;
  let previousLibrary = null;
  let previousHeadings = "";
  let copyTimer = 0, zoom = 1;
  let paletteUpdate;
  const banner = node("div", "mu-notice");
  banner.hidden = true;
  banner.setAttribute("role", "alert");
  const message = node("span");
  banner.append(message, actionButton("Dismiss message", "close", clearError));
  function showError(error) {
    message.textContent = error?.message || String(error || "");
    banner.hidden = !message.textContent;
  }
  function clearError() { banner.hidden = true; message.textContent = ""; }
  function run(name, ...args) {
    try { return Promise.resolve(actions[name](...args)).catch(showError); }
    catch (e) { showError(e); return Promise.resolve(); }
  }

  const library = node("section", "mu-library");
  library.setAttribute("aria-label", "Note library");
  const libraryTop = node("div", "mu-library-top mu-drag");
  const libraryBody = node("div", "mu-library-body");
  const libraryHeader = node("header", "mu-library-header mu-drag");
  const logo = node("img", "mu-wordmark");
  logo.src = wordmark; logo.alt = "Mu";
  const cloud = actionButton("Cloud sync", "cloud", () => run("cloud"));
  const settings = actionButton("Settings", "settings", e => settingsMenu(e.currentTarget));
  libraryHeader.append(logo, node("span", "mu-spacer"));
  if (actions.cloud) libraryHeader.append(cloud);
  libraryHeader.append(settings);
  const filters = node("div", "mu-filters");
  const switcher = node("div", "mu-layout-switch");
  const list = actionButton("List", "list", () => run("setSession", { list: true }));
  const cards = actionButton("Cards", "grid", () => run("setSession", { list: false }));
  list.append("List"); cards.append("Cards");
  switcher.append(list, cards);
  const searchLabel = node("label", "mu-search");
  const search = node("input");
  search.type = "search"; search.placeholder = "Search names or text"; search.setAttribute("aria-label", "Search names or text");
  search.addEventListener("input", () => run("search", search.value, model.folder || ""));
  searchLabel.append(icon("search"), search);
  const folder = actionButton("Filter by folder", "filter", e => folderMenu(e.currentTarget));
  const sort = actionButton("Sort notes", "sort", e => menu(e.currentTarget, [
    ["Last modified", () => run("setSession", { order: 1 }), model.session.order === 1],
    ["File name", () => run("setSession", { order: 0 }), model.session.order === 0],
  ]));
  filters.append(switcher, node("span", "mu-spacer"), searchLabel, folder, sort);
  const folderChip = actionButton("Clear folder filter", null, () => run("search", search.value, ""));
  folderChip.className = "mu-folder-chip";
  const notes = node("div", "mu-notes");
  notes.setAttribute("aria-label", "Notes");
  libraryBody.append(libraryHeader, filters, folderChip, notes);
  library.append(libraryTop, libraryBody);

  const workspace = node("section", "mu-workspace");
  const outline = node("aside", "mu-outline");
  outline.setAttribute("aria-label", "Outline sidebar");
  const outlineTop = node("div", "mu-outline-top mu-drag");
  const outlineList = node("nav", "mu-outline-list");
  outline.append(outlineTop, node("h2", "", "Outline"), outlineList);
  const sheet = node("section", "mu-sheet");
  sheet.setAttribute("aria-label", "Note sheet");
  const nav = node("nav", "mu-note-nav mu-drag");
  const back = actionButton("Back to library", "back", () => run("home"));
  const copy = actionButton(actions.importMarkdown ? "Copy note link" : "Copy file path", "copy", async () => {
    try {
      await actions.copyPath();
      copy.replaceChildren(icon("check"));
      clearTimeout(copyTimer);
      copyTimer = setTimeout(() => copy.replaceChildren(icon("copy")), 1500);
    } catch (error) { showError(error); }
  });
  const title = actionButton("Switch notes", null, e => picker(e.currentTarget));
  title.className = "mu-note-title";
  title.setAttribute("aria-haspopup", "menu");
  const titleText = node("span");
  title.replaceChildren(titleText, icon("down"));
  const events = actionButton("事件流", "timeline", () => run("toggleCollab"));
  const done = actionButton("Dismiss keyboard", null, () => document.activeElement?.blur());
  done.className = "mu-keyboard-done";
  nav.append(back, node("span", "mu-spacer mu-drag"), done, copy, title, events);
  const conflict = node("section", "mu-save-conflict");
  conflict.setAttribute("aria-label", "Save conflict"); conflict.hidden = true;
  const conflictText = node("p", "", "The note on disk has changed.");
  conflictText.setAttribute("role", "alert");
  conflict.append(conflictText, actionButton("Save as", null, () => pathForm("saveCopy", model.current)),
    actionButton("Discard changes", null, confirmDiscard), actionButton("Retry", null, () => run("retry")));
  const editorParent = node("div", "mu-editor-parent");
  const rail = actionButton("Toggle outline sidebar", null, toggleOutline);
  rail.className = "mu-outline-toggle"; rail.replaceChildren();
  const edge = actionButton("Close outline", null, toggleOutline);
  edge.className = "mu-outline-scrim"; edge.replaceChildren();
  const backEdge = node("div", "mu-back-edge");
  swipe(backEdge, 64, delta => { if (delta > 0) run("home"); });
  sheet.append(nav, conflict, editorParent, edge, backEdge, rail);
  const timelineParent = node("aside", "mu-timeline-parent");
  timelineParent.setAttribute("aria-label", "事件流");
  const closeTimeline = actionButton("关闭事件流", null, () => run("toggleCollab"));
  closeTimeline.className = "mu-timeline-scrim"; closeTimeline.replaceChildren();
  const timelineEdge = node("div", "mu-timeline-edge");
  let edgeDrag;
  timelineEdge.addEventListener("pointerdown", event => {
    if (event.button !== 0 || !event.isPrimary) return;
    const progress = Number(getComputedStyle(workspace).getPropertyValue("--mu-stream-progress"));
    edgeDrag = {id:event.pointerId, start:event.clientX, progress};
    timelineEdge.setPointerCapture(event.pointerId);
    workspace.classList.add("mu-edge-dragging");
    workspace.style.setProperty("--mu-stream-progress", progress);
  });
  timelineEdge.addEventListener("pointermove", event => {
    if (event.pointerId !== edgeDrag?.id) return;
    const delta = (edgeDrag.start - event.clientX) / timelineParent.offsetWidth;
    const progress = Math.max(0, Math.min(1, edgeDrag.progress + delta));
    workspace.style.setProperty("--mu-stream-progress", progress);
    if (progress > 0 && model.session.sidebarOpen) run("setSession", {sidebarOpen:false});
  });
  function releaseEdge(event) {
    if (event.pointerId !== edgeDrag?.id) return;
    const delta = edgeDrag.start - event.clientX;
    edgeDrag = null;
    workspace.classList.remove("mu-edge-dragging");
    if (event.type === "pointerup" && Math.abs(delta) > 42 && (delta > 0) !== !!model.collabOpen) run("toggleCollab");
    workspace.style.removeProperty("--mu-stream-progress");
  }
  timelineEdge.addEventListener("pointerup", releaseEdge);
  timelineEdge.addEventListener("lostpointercapture", releaseEdge);
  workspace.append(outline, sheet, closeTimeline, timelineParent, timelineEdge);
  library.prepend(banner);
  root.replaceChildren(library, workspace);
  const importPicker = node("input");
  if (actions.importMarkdown) {
    importPicker.type = "file";
    importPicker.accept = ".md,.markdown";
    importPicker.multiple = true;
    importPicker.hidden = true;
    importPicker.setAttribute("aria-label", "Import Markdown");
    root.append(importPicker);
    importPicker.addEventListener("change", () => {
      const files = Array.from(importPicker.files);
      importPicker.value = "";
      const folder = model.home ? model.folder : model.current.split("/").slice(0,-1).join("/");
      if (files.length) run("importMarkdown", files, folder || "");
    });
  }
  function swipe(element, minimum, finish) {
    let start = null;
    element.addEventListener("pointerdown", event => {
      if (event.button !== 0 || !event.isPrimary) return;
      start = {id: event.pointerId, x: event.clientX, y: event.clientY};
      element.setPointerCapture(event.pointerId);
    });
    element.addEventListener("pointerup", event => {
      if (event.pointerId !== start?.id) return;
      const delta = event.clientX - start.x, drift = Math.abs(event.clientY - start.y);
      start = null;
      if (Math.abs(delta) >= minimum && Math.abs(delta) >= 2 * drift) finish(delta);
    });
    element.addEventListener("lostpointercapture", () => { start = null; });
  }
  function toggleOutline() { run("setSession", { sidebarOpen: !model.session.sidebarOpen }); }
  function closePopup(restore = false, onlyLast = false) {
    if (!popup) return;
    let anchor;
    do {
      anchor = popup.anchor;
      popup.element.remove();
      anchor?.setAttribute("aria-expanded", "false");
      popup = popup.parent;
    } while (!onlyLast && popup);
    if (restore) anchor?.focus({preventScroll:true});
  }
  function closeModal() {
    if (!modal) return;
    modal.close();
    modal.remove();
    modal = null;
    paletteUpdate = null;
  }
  function menu(anchor, rows, position, recent = false, parent = null) {
    if (popup?.anchor === anchor && !position) { if (!parent) closePopup(true); return; }
    if (parent) {
      if (popup !== parent) closePopup(false, true);
    } else closePopup();
    const element = node("div", recent ? "mu-menu mu-menu-recent" : "mu-menu");
    element.tabIndex = -1;
    element.setAttribute("role", "menu");
    const level = {anchor,element,parent};
    const marks = recent || rows.some(row => row && typeof row[2] === "boolean");
    for (const row of rows) {
      if (!row) { element.append(node("hr")); continue; }
      const [label, action, selected, detail] = row;
      const button = actionButton(label, null);
      const submenu = Array.isArray(action);
      const openSubmenu = () => menu(button, action, null, false, level);
      button.setAttribute("role", selected === undefined ? "menuitem" : "menuitemradio");
      if (selected !== undefined) button.setAttribute("aria-checked", String(selected));
      button.replaceChildren();
      if (marks) {
        const mark = node("span","mu-menu-check");
        if (selected || recent && label === "New note") mark.append(icon(selected ? "check" : "plus"));
        button.append(mark);
      }
      button.append(node("span", "mu-menu-label", label));
      if (detail) button.append(node("small", "", detail));
      if (submenu) {
        const arrow = icon("down"); arrow.classList.add("mu-menu-chevron");
        button.append(arrow); button.setAttribute("aria-haspopup","menu");
        button.addEventListener("pointerenter", openSubmenu);
      }
      button.addEventListener("click", () => {
        if (submenu) return openSubmenu();
        closePopup(true);
        try { Promise.resolve(action()).catch(showError); } catch (e) { showError(e); }
      });
      element.append(button);
    }
    root.append(element);
    const bounds = anchor.getBoundingClientRect(), size = element.getBoundingClientRect();
    let left = position?.x ?? bounds.right - size.width;
    let top = position?.y ?? bounds.bottom + (recent ? 0 : 4);
    if (parent) {
      left = bounds.right + size.width + 4 <= innerWidth ? bounds.right + 4 : bounds.left - size.width - 4;
      top = bounds.top - 4;
    } else if (!position && top + size.height > innerHeight - 5) top = bounds.top - size.height - 4;
    element.style.left = Math.max(5, Math.min(innerWidth - size.width - 5, left)) / zoom + "px";
    element.style.top = Math.max(5, Math.min(innerHeight - size.height - 5, top)) / zoom + "px";
    anchor.setAttribute("aria-expanded", "true");
    popup = level;
    element.focus({preventScroll:true});
    element.addEventListener("keydown", e => {
      if (e.key === "Escape" || (e.key === "ArrowLeft" && parent)) {
        e.preventDefault(); closePopup(true,true); return;
      }
      const target = document.activeElement;
      if (e.key === "ArrowRight" && target?.hasAttribute("aria-haspopup")) {
        e.preventDefault(); target.click(); popup?.element.querySelector("button")?.focus(); return;
      }
      if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) return;
      const items = [...element.querySelectorAll("button")];
      const from = items.indexOf(target);
      const at = e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 :
        e.key === "ArrowDown" ? (from + 1) % items.length : (from <= 0 ? items.length - 1 : from - 1);
      items[at]?.focus(); e.preventDefault();
    });
  }
  const outsideMenu = e => {
    for (let level = popup; level; level = level.parent) {
      if (level.element.contains(e.target) || level.anchor.contains(e.target)) return;
    }
    closePopup();
  };
  document.addEventListener("pointerdown", outsideMenu, true);
  document.addEventListener("focusin", outsideMenu);
  function layoutWidths() {
    const width = root.clientWidth / zoom;
    root.classList.toggle("mu-slide-over", width < 760 || matchMedia("(pointer:coarse)").matches);
    root.classList.toggle("mu-library-narrow", width < 620);
    root.classList.toggle("mu-search-stacked", width - (width < 620 ? 32 : 64) < 465);
  }
  const onResize = () => { layoutWidths(); closePopup(); };
  window.addEventListener("resize", onResize);
  function allNotes() { return (model.allEntries || model.entries || []).filter(e => !e.Dir); }
  function picker(anchor) {
    const recent = allNotes().slice().sort((a,b) => new Date(b.Modified) - new Date(a.Modified));
    const rows = [["New note", () => run("newNote", model.folder || "")]];
    if (actions.exportMarkdown) rows.push(["Export Markdown", () => run("exportMarkdown", model.current)]);
    menu(anchor, [...rows, null,
      ...recent.map(entry => [noteTitle(entry), () => run("open", entry.Path), entry.Path === model.current, dateInfo(entry.Modified).menuStamp])], null, true);
  }
  function settingsMenu(anchor) {
    const rows = [["Keyboard sound", sounds.map(name =>
      [name, () => run("setSession", {keySound: name}), name === model.session.keySound])]];
    if (actions.importMarkdown) rows.push(null, ["Import Markdown…", () => importPicker.click()]);
    menu(anchor, rows);
  }
  function folderMenu(anchor) {
    const folders = model.folders || (model.allEntries || model.entries || []).filter(e => e.Dir).map(e => e.Path);
    const current = model.folder || "";
    const rows = ["", ...folders.map(v => typeof v === "string" ? v : v.Path)].map(path =>
      [path || "All folders", () => run("search", search.value, path), path === current]);
    rows.push(null, ["New folder", () => pathForm("newFolder", current)]);
    if (current) rows.push(["Rename folder", () => pathForm("rename", current, true)],
      ["Delete folder…", () => pathForm("remove", current, true)]);
    menu(anchor, rows);
  }
  function makeModal(label) {
    closePopup(); closeModal();
    const dialog = node("dialog", "mu-dialog");
    dialog.setAttribute("aria-label", label);
    root.append(dialog); modal = dialog;
    dialog.addEventListener("cancel", e => { e.preventDefault(); closeModal(); });
    dialog.addEventListener("click", e => { if (e.target === dialog && !inside(dialog, e)) closeModal(); });
    return dialog;
  }
  function inside(element, event) {
    const r = element.getBoundingClientRect();
    return event.clientX >= r.left && event.clientX <= r.right && event.clientY >= r.top && event.clientY <= r.bottom;
  }
  function confirmDiscard() {
    const dialog = makeModal("Discard your changes?");
    const form = node("form");
    form.append(node("h2", "", "Discard your changes?"),
      node("p", "", "Reload the version on disk? If the file was removed, this note will close."), node("code", "", model.current));
    const buttons = node("footer");
    const cancel = actionButton("Cancel", null, closeModal);
    buttons.append(cancel, actionButton("Discard changes", null, async () => {
      try { await actions.discardDraft(); if (modal === dialog) closeModal(); }
      catch (e) { form.append(node("p", "mu-dialog-error", e.message || String(e))); }
    }));
    form.append(buttons); dialog.append(form); dialog.showModal(); cancel.focus();
  }
  function pathForm(kind, target = "", isFolder = false) {
    const removing = kind === "remove";
    const labels = { remove: ["Confirm deletion", "Delete"], newFolder: ["New folder", "Create"], rename: ["Rename", "Save"], saveCopy: ["Save a copy", "Save as"] };
    const [heading, submitLabel] = labels[kind];
    const dialog = makeModal(heading);
    const form = node("form");
    const error = node("div", "mu-dialog-error"); error.setAttribute("role", "alert");
    const footer = node("footer");
    const cancel = actionButton("Cancel", null, closeModal);
    const submit = node("button", "mu-primary", submitLabel); submit.type = "submit";
    footer.append(cancel, submit);
    const input = node("input");
    form.append(node("h2", "", heading));
    if (removing) {
      form.append(node("p", "", isFolder ? "Permanently delete this folder and everything in it?" : "Permanently delete this note?"), node("code", "", target));
    } else {
      input.setAttribute("aria-label", "Relative path");
      input.placeholder = kind === "newFolder" ? "Folder name" : "Note name.md";
      input.autocomplete = "off"; input.required = true;
      input.value = kind === "newFolder" ? (target ? target + "/" : "") : kind === "saveCopy" ? target.replace(/\.md$/i, "") + " (copy).md" : target;
      const label = node("label", "mu-path-label");
      label.append(node("small", "", (model.rootName || "") + " /"), input);
      form.append(label);
    }
    form.append(error, footer); dialog.append(form); dialog.showModal();
    if (removing) cancel.focus();
    else { input.focus(); input.setSelectionRange(input.value.lastIndexOf("/") + 1, input.value.replace(/\.md$/i, "").length); }
    form.addEventListener("submit", async e => {
      e.preventDefault();
      if (submit.disabled) return;
      submit.disabled = true;
      try {
        let name = input.value.trim();
        if (!removing && (!name || name.split("/").some(p => !p || p === "." || p === "..") || /[\\:\x00]/.test(name))) {
          throw Error("Enter a path relative to the workspace, using / between folders.");
        }
        if (kind !== "newFolder" && !isFolder && name && !/\.md$/i.test(name)) name += ".md";
        if (removing) await actions.remove(target);
        else if (kind === "rename") await actions.rename(target, name);
        else await actions[kind](name);
        if (modal === dialog) closeModal();
      } catch (e) { error.textContent = e.message || String(e); }
      finally { submit.disabled = false; }
    });
  }
  function openPalette() {
    const dialog = makeModal("Command palette");
    dialog.classList.add("mu-palette");
    const input = node("input");
    input.setAttribute("aria-label", "Search commands and notes");
    input.placeholder = "Find a command or note…";
    const results = node("div", "mu-palette-results");
    const searchRow = node("div", "mu-palette-search");
    const searchIcon = icon("search");
    const back = actionButton("Back to commands", "back", () => setPage(false));
    const footer = node("footer", "mu-palette-footer");
    const touch = matchMedia("(pointer:coarse)").matches;
    const dismiss = touch ? actionButton("Close command palette", "close", closeModal) : node("kbd", "", "Esc");
    searchRow.append(searchIcon, back, input, dismiss);
    dialog.append(searchRow, results, footer); dialog.showModal(); input.focus();
    let soundPage = false, selected = 0, choices = [];
    function setPage(sounds) {
      soundPage = sounds;
      input.value = "";
      input.placeholder = sounds ? "Choose keyboard sound…" : "Find a command or note…";
      rebuild(); input.focus();
    }
    const openSounds = () => setPage(true);
    function choose(index) {
      const choice = choices[index];
      if (!choice) return;
      if (choice.action === openSounds) { openSounds(); return; }
      closeModal(); choice.action();
    }
    function highlight() {
      for (const [index, item] of [...results.children].entries()) item.classList.toggle("selected", index === selected);
      results.children[selected]?.scrollIntoView({block: "nearest"});
    }
    function rebuild() {
      back.hidden = !soundPage;
      searchIcon.style.display = soundPage ? "none" : "";
      footer.hidden = touch;
      footer.replaceChildren(node("span", "", "↑ ↓  Select"), node("span", "", soundPage ? "↵  Apply" : "↵  Open"));
      if (soundPage) footer.append(node("span", "", "⌫  Back"));
      const query = input.value.trim().toLowerCase();
      choices = [];
      const add = (title, hint, action, image, terms = "") => {
        const text = (title + " " + terms).toLowerCase();
        let score = query ? text.indexOf(query) : 0;
        if (score < 0) {
          let cursor = 0;
          for (const char of query) {
            const i = text.indexOf(char, cursor);
            if (i < 0) return;
            cursor = i + 1;
          }
          score = text.length + cursor;
        }
        choices.push({title, hint, action, score, image});
      };
      if (!soundPage) {
        const recent = allNotes().slice().sort((a,b) => new Date(b.Modified) - new Date(a.Modified));
        const choices = query ? recent : recent.filter(e => model.home || e.Path !== model.current).slice(0,3);
        for (const e of choices) add(noteTitle(e), e.Path.split("/").slice(0,-1).join("/"), () => run("open", e.Path), "document", e.Path);
        add("New note", shortcut("N"), () => run("newNote", model.folder || ""), "compose");
        if (actions.importMarkdown) add("Import Markdown…", "", () => importPicker.click(), "document", "导入");
        if (!model.home) {
          if (actions.exportMarkdown) add("Export Markdown", "", () => run("exportMarkdown", model.current), "document", "下载 导出");
          add("Insert table", "", () => run("insertTable"), "compose", "表格 插入表格");
          add("Back to library", shortcut("["), () => run("home"), "home");
          add("Toggle outline sidebar", shortcut("⇧O"), toggleOutline, "outline");
          add("Toggle timeline", "", () => run("toggleCollab"), "timeline", "事件流");
          add("Format CJK spacing", "", () => run("formatCJK"), "compose", "中英文空格 排版 格式化");
        }
        add("Keyboard sound", (model.session.keySound || "Off") + " ›", openSounds, "settings", "键盘声 音效");
        if (actions.cloud) add("Cloud sync", "", () => run("cloud"), "cloud", "settings");
      }
      if (soundPage || query) for (const name of sounds) {
        if (!soundPage && name === model.session.keySound) continue;
        add(soundPage ? name : "Keyboard sound: " + name, model.session.keySound === name ? "Current" : "",
          () => run("setSession", {keySound: name}), model.session.keySound === name ? "check" : "settings", "keyboard sound 键盘声 音效");
      }
      choices.sort((a, b) => a.score - b.score);
      selected = soundPage && !query ? Math.max(0, choices.findIndex(c => c.title === model.session.keySound)) : 0;
      results.replaceChildren(...choices.map(({title, hint, image}, index) => {
        const button = actionButton(title, null, () => choose(index));
        button.replaceChildren(icon(image), node("span", "", title), node("small", "", hint));
        return button;
      }));
      if (!choices.length) results.append(node("p", "mu-empty", "No matching commands or notes"));
      highlight();
    }
    paletteUpdate = rebuild;
    input.addEventListener("input", rebuild);
    input.addEventListener("keydown", e => {
      if (e.isComposing) return;
      if (soundPage && (e.key === "Escape" || (e.key === "Backspace" && !input.value))) {
        e.preventDefault(); setPage(false); return;
      }
      if (!choices.length) return;
      if (e.key === "Enter") { e.preventDefault(); choose(selected); }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        selected = (selected + (e.key === "ArrowDown" ? 1 : -1) + choices.length) % choices.length;
        highlight();
      }
    });
    rebuild();
  }

  const pendingPreviews = new WeakMap();
  const previewObserver = new IntersectionObserver(changes => {
    for (const {target, isIntersecting} of changes) {
      if (!isIntersecting) continue;
      const entry = pendingPreviews.get(target);
      if (entry) renderPreview(target, entry, actions.imageURL);
      previewObserver.unobserve(target); pendingPreviews.delete(target);
    }
  }, {root: notes, rootMargin: "160px"});
  function noteCard(entry, detail, listMode) {
    const card = node("article", "mu-card");
    const button = actionButton(entry.Path, null, () => run("open", entry.Path));
    button.className = "mu-card-open"; button.replaceChildren();
    const title = node("strong", "mu-card-title", noteTitle(entry));
    const time = dateInfo(entry.Modified).stamp;
    const stamp = node("small", "mu-card-stamp", listMode ? time : "Updated " + time + (detail ? " · " + detail : ""));
    if (listMode) {
      const body = node("span", "mu-card-body");
      if (detail) title.append(" · " + detail);
      body.append(title, node("span", "mu-excerpt", (entry.Excerpt || "").replace(/\s+/g, " ")));
      button.append(body, stamp);
    } else {
      button.append(icon("file"), title, stamp);
      if (entry.Preview) {
        const preview = node("span", "mu-preview");
        button.append(preview); pendingPreviews.set(preview, entry); previewObserver.observe(preview);
      } else if (entry.Excerpt) {
        button.append(node("span", "mu-preview", entry.Excerpt));
      }
    }
    const rows = () => {
      const actionsForNote = [["Rename", () => pathForm("rename", entry.Path)]];
      if (actions.exportMarkdown) actionsForNote.push(["Export Markdown", () => run("exportMarkdown", entry.Path)]);
      actionsForNote.push(["Delete…", () => pathForm("remove", entry.Path)]);
      return actionsForNote;
    };
    const extra = actionButton(entry.Path + " actions", "more", e => menu(e.currentTarget, rows()));
    extra.classList.add("mu-card-more");
    card.addEventListener("contextmenu", e => { e.preventDefault(); menu(extra, rows(), {x: e.clientX, y: e.clientY}); });
    card.append(button, extra);
    return card;
  }
  function renderLibrary() {
    const entries = model.entries || [];
    const state = [entries, model.folder, model.query, model.session.list, model.session.order];
    if (previousLibrary && state.every((v,i) => v === previousLibrary[i])) return;
    previousLibrary = state;
    const listing = !!model.session.list;
    list.setAttribute("aria-pressed", String(listing)); cards.setAttribute("aria-pressed", String(!listing));
    folderChip.hidden = !model.folder; folderChip.textContent = model.folder ? model.folder + " ×" : "";
    if (document.activeElement !== search) search.value = model.query || "";
    notes.classList.toggle("mu-list", listing);
    previewObserver.disconnect();
    const contents = document.createDocumentFragment();
    if (!entries.length && model.query?.trim()) contents.append(node("p", "mu-empty", "No matching notes"));
    const names = new Map();
    for (const e of entries) names.set(noteTitle(e), (names.get(noteTitle(e)) || 0) + 1);
    const groups = new Map();
    const byDate = model.session.order === 1;
    const today = byDate && (!entries.length || dateInfo(entries[0].Modified).group !== "Future dates") ? "Today" : "";
    groups.set(today, [null]);
    for (const e of entries) {
      if (e.Dir) continue;
      const key = byDate ? dateInfo(e.Modified).group : "";
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(e);
    }
    for (const [heading, members] of groups) {
      if (heading) contents.append(node("h2", "mu-date-heading", heading));
      const grid = node("div", "mu-card-grid");
      for (const entry of members) {
        if (entry) {
          const path = entry.Path, base = path.split("/").at(-1).replace(/\.md$/i, "");
          const detail = names.get(noteTitle(entry)) > 1 ? (base === noteTitle(entry) ? path.split("/").slice(0,-1).join("/") : path) : "";
          grid.append(noteCard(entry, detail, listing));
        } else {
          const newNote = actionButton("New note", "plus", () => run("newNote", model.folder || ""));
          newNote.className = "mu-new-note"; grid.append(newNote);
        }
      }
      contents.append(grid);
    }
    notes.replaceChildren(contents);
  }
  function renderOutline(headings) {
    const fingerprint = headings.map(h => [h.level, h.line, h.title].join("\n")).join("\t");
    if (previousHeadings === fingerprint && rail.childNodes.length) return;
    previousHeadings = fingerprint;
    const hasTitle = headings[0]?.level === 1;
    const body = hasTitle ? headings.slice(1) : headings;
    const base = body.reduce((min, h) => Math.min(min, h.level), 6);
    outlineRows = []; activeHeading = -1;
    outlineList.replaceChildren();
    for (const [index, h] of headings.entries()) {
      const button = actionButton(h.title, null, () => run("jump", h.line));
      outlineRows.push({line:h.line,button});
      if (hasTitle && index === 0) {
        button.classList.add("mu-outline-title");
        outlineList.append(button, node("hr"));
      } else {
        button.dataset.depth = String(Math.min(3, Math.max(0, h.level - Math.max(2, base))));
        outlineList.append(button);
      }
    }
    if (!headings.length) outlineList.append(node("p", "", "No headings"));
    const ticks = Math.min(8, Math.max(1, headings.length));
    rail.replaceChildren(...Array.from({length: ticks}, () => node("i")));
  }
  let outlineRows = [], activeHeading = -1;
  function updateActiveHeading() {
    if (!outlineRows.length) return;
    const line = actions.firstVisibleLine?.() ?? 1;
    let low = 0, high = outlineRows.length;
    while (low < high) {
      const mid = (low + high) >>> 1;
      if (outlineRows[mid].line <= line) low = mid + 1;
      else high = mid;
    }
    const active = low - 1;
    if (active === activeHeading) return;
    outlineRows[activeHeading]?.button.removeAttribute("aria-current");
    outlineRows[active]?.button.setAttribute("aria-current", "location");
    activeHeading = active;
    const tick = Math.floor(active * rail.children.length / outlineRows.length);
    for (const [index, marker] of [...rail.children].entries()) marker.classList.toggle("active", index === tick);
  }
  editorParent.addEventListener("scroll", updateActiveHeading, true);
  function render(next) {
    const old = model;
    model = next;
    const home = !!model.home;
    if (old.home !== model.home || old.current !== model.current) closePopup();
    library.hidden = !home; workspace.hidden = home;
    if (home && banner.parentElement !== library) library.prepend(banner);
    if (!home && banner.parentElement !== sheet) nav.after(banner);
    conflict.hidden = !model.conflict;
    if (old.conflict && !model.conflict) clearError();
    const nextZoom = zoomFactors[Math.max(0, Math.min(8, (model.session.zoomStep || 0) + 3))];
    if (!root.style.getPropertyValue("--mu-zoom") || nextZoom !== zoom) {
      zoom = nextZoom;
      root.style.setProperty("--mu-zoom", String(zoom));
      layoutWidths();
    }
    if (home) renderLibrary();
    else {
      if (old.home) previousLibrary = null;
      const entry = (model.allEntries || model.entries || []).find(e => e.Path === model.current);
      titleText.textContent = model.title || (entry ? noteTitle(entry) : noteTitle({Path: model.current || ""}));
      const open = !!model.session.sidebarOpen;
      const revealOutline = open && !workspace.classList.contains("mu-outline-open");
      workspace.classList.toggle("mu-outline-open", open);
      workspace.classList.toggle("mu-reviewing", !!model.reviewing);
      events.classList.toggle("mu-unread", !model.collabOpen && !!model.unreadAgent);
      workspace.classList.toggle("mu-timeline-open", !!model.collabOpen);
      outline.inert = !open; timelineParent.inert = !model.collabOpen;
      rail.setAttribute("aria-expanded", String(open));
      events.setAttribute("aria-expanded", String(!!model.collabOpen));
      renderOutline(model.headings || []);
      updateActiveHeading();
      if (revealOutline) outlineRows[activeHeading]?.button.scrollIntoView({block:"nearest",container:"nearest"});
    }
    if (paletteUpdate && old.allEntries !== next.allEntries) paletteUpdate();
  }
  return { editorParent, timelineParent, slideOver: () => root.classList.contains("mu-slide-over"), render, showError, clearError, closePopup,
    openCloud: () => run("cloud"), openPalette,
    saveCopy: () => pathForm("saveCopy", model.current || ""),
    destroy() {
      closePopup(); closeModal(); previewObserver.disconnect(); clearTimeout(copyTimer);
      document.removeEventListener("pointerdown", outsideMenu, true);
      document.removeEventListener("focusin", outsideMenu);
      window.removeEventListener("resize", onResize);
      editorParent.removeEventListener("scroll", updateActiveHeading, true);
    },
  };
}

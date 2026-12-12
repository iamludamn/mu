import {GFM, parser} from "@lezer/markdown";
import wordmark from "../../assets/wordmark.svg";
import {actionButton, icon, node, noteTitle, shortcut} from "./controls.js";
import {childFolders, dateInfo, noteGroups, parentFolder, visibleNotes} from "./library-model.js";
import {folderMotion} from "./library-motion.js";
import "./library.css";

const markdown = parser.configure(GFM);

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
        picture.draggable = false;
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

export function createLibrary({actions, run, menu, pathForm, settingsMenu}) {
  let model, previous;
  const element = node("section", "mu-library");
  element.setAttribute("aria-label", "Note library");
  const body = node("div", "mu-library-body");
  const header = node("header", "mu-library-header mu-drag");
  const logo = node("img", "mu-wordmark");
  logo.src = wordmark;
  logo.alt = "Mu";
  const cloud = actionButton("Cloud sync", "cloud", () => run("cloud"));
  const settings = actionButton("Settings", "settings", () => settingsMenu(settings));
  settings.setAttribute("aria-haspopup", "menu");
  const utilities = node("div", "mu-library-utilities");
  if (actions.cloud) utilities.append(cloud);
  utilities.append(settings);

  const filters = node("div", "mu-filters");
  const searchLabel = node("label", "mu-search");
  const search = node("input");
  search.type = "search";
  search.placeholder = "Search notes";
  search.setAttribute("aria-label", "Search notes by name or text");
  search.autocomplete = "off";
  const filterBy = path => run("search", search.value, path);
  search.addEventListener("input", () => filterBy(model.folder));
  searchLabel.append(icon("search"), search);
  const newFolderRow = ["New folder", () => pathForm("newFolder", model.folder), undefined, shortcut("⇧N"), "plus"];
  const folder = actionButton("Filter by folder", "folder", () => {
    const current = model.folder;
    const rows = ["", ...model.folders].map(path => [path || "All folders", () => filterBy(path), path === current]);
    rows.unshift(newFolderRow, null);
    if (current) rows.push(null, pinAction(current), ["Rename folder", () => pathForm("rename", current, true)],
      ["Delete folder…", () => pathForm("remove", current, true)]);
    menu(folder, rows);
  });
  const sort = actionButton("Sort notes", "sort", () => menu(sort, [
    ["Last modified", () => run("setSession", {order:1}), model.session.order === 1],
    ["File name", () => run("setSession", {order:0}), !model.session.order],
  ]));
  folder.title = "Folders · " + newFolderRow[3] + " to create";
  folder.setAttribute("aria-haspopup", "menu");
  sort.setAttribute("aria-haspopup", "menu");
  filters.append(folder, sort);
  const tools = node("div", "mu-library-tools");
  tools.append(filters, utilities);
  header.append(logo, searchLabel, tools);
  const crumbs = node("nav", "mu-crumbs");
  crumbs.setAttribute("aria-label", "Folder path");
  const notes = node("div", "mu-notes");
  notes.setAttribute("aria-label", "Notes");
  const positions = new Map();
  const newNote = actionButton("New note", "plus", () => run("newNote"));
  newNote.className = "mu-new-note";
  const motion = folderMotion(body, notes, newNote);
  newNote.title += " (" + shortcut("N") + ")";
  notes.addEventListener("contextmenu", e => {
    if (e.defaultPrevented) return;
    e.preventDefault();
    menu(newNote, [
      ["New note", () => run("newNote"), undefined, shortcut("N"), "compose"],
      newFolderRow,
    ], {x:e.clientX, y:e.clientY});
  });
  body.append(header, crumbs, notes);
  element.append(node("div", "mu-library-top mu-drag"), body);

  let pinned, dragged;
  const enter = path => run("search", "", path);
  const canMove = (path, dest) => dest !== parentFolder(path) && dest !== path && !dest.startsWith(path + "/");
  const move = (path, dest) => run("move", path, (dest ? dest + "/" : "") + path.split("/").at(-1));

  function dropTarget(target, dest) {
    target.addEventListener("dragover", e => {
      if (!dragged || !canMove(dragged, dest)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      target.classList.add("mu-drop");
    });
    target.addEventListener("dragleave", e => {
      if (!target.contains(e.relatedTarget)) target.classList.remove("mu-drop");
    });
    target.addEventListener("drop", e => {
      target.classList.remove("mu-drop");
      if (!dragged || !canMove(dragged, dest)) return;
      e.preventDefault();
      move(dragged, dest);
      dragged = null;
    });
  }

  function renderPath() {
    crumbs.hidden = !model.folder;
    crumbs.replaceChildren();
    if (!model.folder) return;
    const root = actionButton("Library", null, () => enter(""));
    dropTarget(root, "");
    crumbs.append(root);
    const parts = model.folder.split("/");
    parts.forEach((name, i) => {
      const path = parts.slice(0, i + 1).join("/");
      const crumb = actionButton(name, null, () => enter(path));
      if (path === model.folder) {
        crumb.setAttribute("aria-current", "page");
        crumb.replaceChildren(node("span", "mu-current-name", name));
      }
      crumb.title = path;
      dropTarget(crumb, path);
      crumbs.append(node("span", "", "/"), crumb);
    });
    crumbs.scrollLeft = crumbs.scrollWidth;
  }

  function pinAction(path) {
    const active = pinned.has(path);
    return [active ? "Unpin" : "Pin", () => {
      const keyboard = document.activeElement.matches(":focus-visible");
      const next = new Set(pinned);
      if (active) next.delete(path); else next.add(path);
      run("setSession", {pinned:[...next]});
      const item = notes.querySelector('[aria-label="' + CSS.escape(path) + '"]');
      if (keyboard) item?.focus({preventScroll:true});
      item?.scrollIntoView({block:"nearest"});
    }, undefined, "", "pin"];
  }

  function attachActions(card, button, path, isFolder) {
    function showActions(position) {
      const targets = ["", ...model.folders].filter(dest => canMove(path, dest))
        .map(dest => [dest || "Library root", () => move(path, dest)]);
      const rows = [pinAction(path)];
      if (targets.length) rows.push(["Move to", targets, undefined, "", "folder"]);
      rows.push(["Rename", () => pathForm("rename", path, isFolder), undefined, "", "compose"]);
      if (!isFolder && actions.exportMarkdown) rows.push(["Export Markdown", () => run("exportMarkdown", path), undefined, "", "export"]);
      rows.push(null, ["Delete…", () => pathForm("remove", path, isFolder), undefined, "", "trash"]);
      menu(extra, rows, position);
    }
    const extra = actionButton(path + " actions", "more", () => showActions());
    extra.setAttribute("aria-haspopup", "menu");
    extra.classList.add("mu-card-more");
    card.addEventListener("contextmenu", e => { e.preventDefault(); showActions({x:e.clientX, y:e.clientY}); });
    button.draggable = true;
    button.addEventListener("dragstart", e => {
      dragged = path;
      e.dataTransfer.setData("application/x-mu-item", path);
      e.dataTransfer.effectAllowed = "move";
    });
    button.addEventListener("dragend", () => {
      dragged = null;
      element.querySelectorAll(".mu-drop").forEach(el => el.classList.remove("mu-drop"));
    });
    if (pinned.has(path)) {
      const description = button.getAttribute("aria-description");
      button.setAttribute("aria-description", description ? "Pinned, " + description : "Pinned");
      const pin = icon("pin");
      pin.classList.add("mu-pin");
      button.querySelector(isFolder ? ".mu-folder-caption" : ".mu-card-stamp").prepend(pin);
    }
    card.append(button, extra);
  }

  function folderCard({path, name, count, cover}) {
    const card = node("article", "mu-folder");
    const button = actionButton(path, null, () => enter(path));
    button.className = "mu-folder-open";
    const stack = node("span", "mu-stack");
    const page = node("span", "mu-card-open mu-folder-page");
    if (cover) page.append(...noteContents(cover, dateInfo(cover.Modified).menuStamp));
    stack.append(page);
    const caption = node("span", "mu-folder-caption");
    const total = count === 1 ? "1 note" : count + " notes";
    caption.append(node("strong", "mu-folder-name", name), node("span", "mu-folder-count", total));
    button.replaceChildren(stack, caption);
    button.title = path + " · " + total;
    button.setAttribute("aria-description", total);
    attachActions(card, button, path, true);
    dropTarget(card, path);
    return card;
  }

  function updateCloud(state = {}) {
    cloud.title = state.Status || (state.Connected ? "Cloud sync connected" : "Cloud sync");
    cloud.classList.toggle("mu-sync-warning", !!state.Notice);
  }

  const pending = new WeakMap();
  const observer = new IntersectionObserver(changes => {
    for (const {target, isIntersecting} of changes) {
      if (!isIntersecting) continue;
      observer.unobserve(target);
      const entry = pending.get(target);
      pending.delete(target);
      if (!target.isConnected || !entry) continue;
      renderPreview(target, entry, actions.imageURL);
    }
  }, {root:notes, rootMargin:"160px"});

  function noteContents(entry, stamp, detail) {
    const title = node("strong", "mu-card-title", noteTitle(entry));
    const preview = node("span", "mu-preview");
    if (entry.Preview) {
      pending.set(preview, entry);
      observer.observe(preview);
    } else preview.textContent = entry.Excerpt || "";
    const time = node("time", "mu-card-stamp", stamp + (detail ? " · " + detail : ""));
    time.dateTime = entry.Modified;
    time.title = "Updated " + time.textContent;
    return [title, preview, time];
  }

  function noteCard(entry, stamp, detail) {
    const card = node("article", "mu-card");
    const button = actionButton(entry.Path, null, () => run("open", entry.Path));
    button.className = "mu-card-open";
    button.replaceChildren(...noteContents(entry, stamp, detail));
    attachActions(card, button, entry.Path, false);
    return card;
  }

  function render(next) {
    model = next;
    updateCloud(model.cloud);
    const byDate = model.session.order === 1;
    const changedView = !previous || previous.folder !== model.folder || previous.byDate !== byDate;
    const animateChange = previous && changedView && !matchMedia("(prefers-reduced-motion: reduce)").matches;
    const pinsChanged = previous?.pins !== model.session.pinned;
    if (!changedView && !pinsChanged && previous.allEntries === model.allEntries &&
        previous.folders === model.folders && previous.query === model.query) return;
    motion.cancel();
    const navigating = previous && previous.folder !== model.folder && !previous.query && !model.query;
    const transition = navigating && animateChange ? motion.prepare(previous.folder, model.folder) : null;
    if (navigating) positions.set(previous.folder, [notes.scrollTop, body.scrollTop]);
    const restore = navigating && (!model.folder || previous.folder.startsWith(model.folder + "/")) && positions.get(model.folder);
    if (changedView || previous.query !== model.query) { notes.scrollTop = 0; body.scrollTop = 0; }
    if (search.value !== model.query) search.value = model.query;
    const entries = visibleNotes(model);
    previous = {allEntries:model.allEntries, folders:model.folders, folder:model.folder, byDate, query:model.query, pins:model.session.pinned};
    pinned = new Set(model.session.pinned);
    renderPath();
    observer.disconnect();
    dragged = null;
    const content = document.createDocumentFragment();
    const folders = model.query.trim() ? [] : childFolders(model, pinned);
    if (!entries.length && model.query.trim()) content.append(node("p", "mu-empty", "No matching notes"));
    const names = new Set(), duplicates = new Set();
    for (const entry of entries) {
      const title = noteTitle(entry);
      if (names.has(title)) duplicates.add(title);
      names.add(title);
    }
    const groups = [...noteGroups(entries, byDate, new Date(), pinned)];
    // Keep stacks outside date and pin headings, but let ungrouped notes
    // flow alongside them. The create tile always occupies the first slot.
    if (folders.length && groups[0][0]) groups.splice(0, entries.length ? 0 : 1, ["", []]);
    let first = true;
    for (const [heading, members] of groups) {
      if (heading || !first) content.append(node("h2", "mu-date-heading", heading || "Notes"));
      const grid = node("div", "mu-card-grid");
      if (first) {
        grid.append(newNote);
        for (const child of folders) grid.append(folderCard(child));
        first = false;
      }
      for (const {entry, stamp} of members) {
        const parent = parentFolder(entry.Path);
        let detail = parent === model.folder ? "" : parent;
        if (duplicates.has(noteTitle(entry))) {
          const path = entry.Path.split("/");
          const base = path.pop().replace(/\.md$/i, "");
          detail = base === noteTitle(entry) ? path.join("/") : entry.Path;
        }
        grid.append(noteCard(entry, stamp, detail));
      }
      content.append(grid);
    }
    notes.replaceChildren(content);
    if (restore) [notes.scrollTop, body.scrollTop] = restore;
    if (animateChange && !transition?.()) {
      notes.animate([{opacity:.55}, {opacity:1}], {duration:150, easing:"ease-out"});
    }
  }
  return {element, render, updateCloud, destroy:() => { motion.cancel(); observer.disconnect(); }};
}

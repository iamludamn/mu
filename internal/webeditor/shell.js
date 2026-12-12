import "./shell.css";
import {actionButton, icon, node, noteTitle, shortcut} from "./controls.js";
import {dateInfo} from "./library-model.js";
import {createLibrary} from "./library.js";

const sounds = ["Off", "Thocky", "Creamy", "Tactile"];
const zoomFactors = [.75, .8, .9, 1, 1.1, 1.25, 1.5, 1.75, 2];

export function createShell(root, actions) {
  root.classList.add("mu-app");
  let model = { home: true, allEntries: [], session: {} };
  let popup = null;
  let modal = null;
  let previousHeadings = "";
  let copyTimer = 0, zoom = 1;
  let paletteUpdate;
  const systemDark = matchMedia("(prefers-color-scheme: dark)");
  function applyAppearance() {
    const setting = model.session.appearance;
    const dark = setting === "dark" || setting === "system" && systemDark.matches;
    const next = dark ? "dark" : "light";
    if (root.dataset.appearance !== next) root.dataset.appearance = next;
  }
  systemDark.addEventListener("change", applyAppearance);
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

  const libraryView = createLibrary({actions, run, menu, pathForm, openPalette, settingsMenu, importFiles:() => importPicker.click()});
  const library = libraryView.element;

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
  back.classList.add("mu-to-library");
  back.append(node("span", "", "Library"));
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
  const done = actionButton("Dismiss keyboard", "keyboard", () => document.activeElement?.blur());
  done.classList.add("mu-keyboard-done");
  const commands = actionButton("Command palette", "command", openPalette);
  commands.title += " (" + shortcut("K") + ")";
  nav.append(back, node("span", "mu-spacer mu-drag"), title, node("span", "mu-spacer mu-drag"), done, commands, copy, events);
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
    element.setAttribute("aria-label", anchor.getAttribute("aria-label"));
    const marks = recent || rows.some(row => row && typeof row[2] === "boolean");
    for (const row of rows) {
      if (!row) { element.append(node("hr")); continue; }
      const [label, action, selected, detail, image] = row;
      const button = actionButton(label, null);
      const submenu = Array.isArray(action);
      const openSubmenu = () => menu(button, action, null, false, level);
      button.setAttribute("role", selected === undefined ? "menuitem" : "menuitemradio");
      if (selected !== undefined) button.setAttribute("aria-checked", String(selected));
      button.replaceChildren();
      if (image) button.append(icon(image));
      if (image === "trash") button.classList.add("mu-destructive");
      if (marks && !image) {
        const mark = node("span","mu-menu-check");
        if (selected || recent && label === "New note") mark.append(icon(selected ? "check" : "plus"));
        button.append(mark);
      }
      button.append(node("span", "mu-menu-label", label));
      if (detail) button.append(node("small", "", detail));
      if (submenu) {
        const arrow = icon("down"); arrow.classList.add("mu-menu-chevron");
        button.append(arrow); button.setAttribute("aria-haspopup","menu");
        button.addEventListener("pointerenter", e => { if (e.pointerType === "mouse") openSubmenu(); });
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
    const side = anchor.closest(".mu-library-side")?.getBoundingClientRect();
    let left = position?.x ?? (recent ? (bounds.left + bounds.right - size.width) / 2 : bounds.right - size.width);
    let top = position?.y ?? bounds.bottom + (recent ? 0 : 4);
    if (parent) {
      left = bounds.right + size.width + 4 <= innerWidth ? bounds.right + 4 : bounds.left - size.width - 4;
      top = bounds.top - 4;
    } else if (!position && side?.width) {
      left = side.right + 6;
      top = bounds.bottom - size.height;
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
  }
  const onResize = () => { layoutWidths(); closePopup(); };
  window.addEventListener("resize", onResize);
  function recentNotes() {
    return model.allEntries.slice().sort((a,b) => b.Modified.localeCompare(a.Modified));
  }
  function picker(anchor) {
    const recent = recentNotes();
    const rows = [["New note", () => run("newNote")]];
    if (actions.exportMarkdown) rows.push(["Export Markdown", () => run("exportMarkdown", model.current)]);
    menu(anchor, [...rows, null,
      ...recent.map(entry => [noteTitle(entry), () => run("open", entry.Path), entry.Path === model.current, dateInfo(entry.Modified).menuStamp])], null, true);
  }
  function settingsMenu(anchor) {
    const appearance = model.session.appearance || "light";
    const rows = [
      ["Appearance", ["Light", "Dark", "System"].map(name =>
        [name, () => run("setSession", {appearance:name.toLowerCase()}), name.toLowerCase() === appearance])],
      ["Keyboard sound", sounds.map(name =>
        [name, () => run("setSession", {keySound:name}), name === (model.session.keySound || "Off")])],
    ];
    rows.push(["Command palette", openPalette, undefined, shortcut("K")]);
    if (actions.importMarkdown) rows.push(null, ["Import Markdown…", () => importPicker.click()]);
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
    const submit = node("button", removing ? "mu-primary mu-destructive" : "mu-primary", submitLabel); submit.type = "submit";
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
        const recent = recentNotes();
        const choices = query ? recent : recent.filter(e => model.home || e.Path !== model.current).slice(0,3);
        for (const e of choices) add(noteTitle(e), e.Path.split("/").slice(0,-1).join("/"), () => run("open", e.Path), "document", e.Path);
        add("New note", shortcut("N"), () => run("newNote"), "compose");
        add("New OpenUI example", "", () => run("newNote", {example:true}), "openui", "示例 图表");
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
    applyAppearance();
    if (old.home !== model.home || old.current !== model.current) closePopup();
    library.hidden = !home; workspace.hidden = home;
    if (home && banner.parentElement !== library) library.prepend(banner);
    if (!home && banner.parentElement !== sheet) nav.after(banner);
    conflict.hidden = !model.conflict;
    if (old.conflict && !model.conflict) clearError();
    const nextZoom = zoomFactors[Math.max(0, Math.min(8, (model.session.zoomStep || 0) + 3))];
    if (!root.style.getPropertyValue("--mu-zoom") || nextZoom !== zoom) {
      closePopup();
      zoom = nextZoom;
      root.style.setProperty("--mu-zoom", String(zoom));
      layoutWidths();
    }
    if (home) libraryView.render(model);
    else {
      const entry = model.allEntries.find(e => e.Path === model.current);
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
  return { editorParent, timelineParent, updateCloud:libraryView.updateCloud, slideOver: () => root.classList.contains("mu-slide-over"), render, showError, clearError, closePopup,
    openCloud: () => run("cloud"), openPalette,
    saveCopy: () => pathForm("saveCopy", model.current || ""),
    destroy() {
      closePopup(); closeModal(); libraryView.destroy(); clearTimeout(copyTimer);
      document.removeEventListener("pointerdown", outsideMenu, true);
      document.removeEventListener("focusin", outsideMenu);
      window.removeEventListener("resize", onResize);
      systemDark.removeEventListener("change", applyAppearance);
      editorParent.removeEventListener("scroll", updateActiveHeading, true);
    },
  };
}

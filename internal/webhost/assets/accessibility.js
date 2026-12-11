// Build the canvas's semantic DOM on demand, just as the desktop editor
// builds its accessibility tree when a screen reader requests it.
window.mygoAccessibilitySurface = (host, enable, act) => {
  const trigger = document.createElement("button");
  trigger.className = "mu-reader-trigger";
  trigger.textContent = "Enable screen reader controls";
  const tree = document.createElement("div");
  tree.className = "mu-reader-tree";
  host.append(trigger, tree);
  trigger.onclick = () => {
    trigger.hidden = true;
    enable();
    tree.querySelector("button, textarea, input")?.focus({ preventScroll: true });
  };

  let elements = new Map();
  const checkRoles = new Set(["checkbox", "radio", "switch", "menuitemcheckbox", "menuitemradio"]);
  const buttonRoles = new Set(["button", "link", "tab", "menuitem", ...checkRoles]);
  const fieldRoles = new Set(["textbox", "combobox"]);
  function element(n) {
    const field = fieldRoles.has(n.Role);
    const tag = field ? (n.Multiline ? "textarea" : "input") : buttonRoles.has(n.Role) ? "button" : "div";
    const el = document.createElement(tag);
    el.dataset.id = n.ID;
    if (tag === "input" && n.Password) el.type = "password";
    if (n.Role !== "text") el.setAttribute("role", n.Role);
    el.addEventListener("focus", () => act(n.ID, "focus"));
    if (tag === "button") el.onclick = e => { e.stopPropagation(); act(n.ID, "press"); };
    if (field) {
      // Keep native selection offsets, including surrogate pairs, in sync with
      // the rune offsets of the accessibility API.
      const select = () => {
        const from = [...el.value.slice(0, el.selectionStart)].length;
        const to = from + [...el.value.slice(el.selectionStart, el.selectionEnd)].length;
        act(n.ID, "select", from, to);
      };
      el.addEventListener("select", select);
      el.addEventListener("input", e => {
        if (e.isComposing) return;
        act(n.ID, "value", el.value);
        select();
      });
      el.addEventListener("compositionend", () => {
        act(n.ID, "value", el.value);
        select();
      });
    }
    return el;
  }
  function attr(el, name, value) {
    if (value === undefined || value === "") {
      if (el.hasAttribute(name)) el.removeAttribute(name);
    } else if (el.getAttribute(name) !== String(value)) {
      el.setAttribute(name, String(value));
    }
  }
  return raw => {
    const nodes = JSON.parse(raw);
    const next = new Map();
    const children = new Map();
    for (const n of nodes) {
      const parentNode = nodes[n.Parent];
      const parent = parentNode ? next.get(parentNode.ID) : tree;
      let el = elements.get(n.ID);
      if (!el || el.dataset.role !== n.Role) {
        el?.remove();
        el = element(n);
        el.dataset.role = n.Role;
      }
      next.set(n.ID, el);
      const last = children.get(parent);
      const before = last ? last.nextElementSibling : parent.firstElementChild;
      if (before !== el) parent.insertBefore(el, before);
      children.set(parent, el);
      attr(el, "aria-label", n.Role === "text" ? undefined : n.Label);
      attr(el, "aria-description", n.Description);
      attr(el, "aria-disabled", n.Disabled || undefined);
      attr(el, "aria-checked", checkRoles.has(n.Role) ? (n.Mixed ? "mixed" : n.Checked) : undefined);
      attr(el, "aria-selected", n.Role === "tab" || n.Role === "treeitem" ? n.Selected : undefined);
      attr(el, "aria-level", n.Level || undefined);
      attr(el, "aria-haspopup", n.Popup);
      attr(el, "aria-expanded", n.Expandable || n.Popup ? n.Expanded : undefined);
      if (fieldRoles.has(n.Role)) {
        if (el.value !== n.Value && document.activeElement !== el) el.value = n.Value;
        el.readOnly = n.ReadOnly;
      } else if (n.Role === "text" && el.textContent !== n.Label) {
        el.textContent = n.Label;
      }
      const box = n.Bounds;
      const origin = parentNode?.Bounds ?? {X:0,Y:0};
      const style = `left:${box.X-origin.X}px;top:${box.Y-origin.Y}px;width:${box.W}px;height:${box.H}px`;
      if (el.dataset.bounds !== style) {
        el.style.cssText = style;
        el.dataset.bounds = style;
      }
    }
    for (const [id, el] of elements) if (!next.has(id)) el.remove();
    elements = next;
  };
};

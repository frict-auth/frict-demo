(tag, ready, href) => {
  const find = (root) => {
    const found = root.querySelector(tag);
    if (found) return found;
    for (const el of root.querySelectorAll("*")) {
      const inner = el.shadowRoot && find(el.shadowRoot);
      if (inner) return inner;
    }
    return null;
  };
  const stage = find(document);
  const root = stage && stage.shadowRoot;
  if (!root || !root.querySelector(ready)) return null;

  const shown = (style) => style.display !== "none" && style.visibility === "visible" && parseFloat(style.fontSize) > 0;
  const pseudo = (el, which, out) => {
    const style = getComputedStyle(el, which);
    const strings = shown(style) && style.content.match(/"(?:[^"\\]|\\.)*"/g);
    const text = strings && strings.map((s) => s.slice(1, -1).replace(/\\([0-9a-f]{1,6}) ?|\\(.)/gi, (_, hex, c) => (hex ? String.fromCodePoint(parseInt(hex, 16)) : c))).join("");
    if (text) out.push(text);
  };
  // Text as rendered: a shadow host by its shadow tree, a slot by what is
  // assigned to it, generated content included, text that has no size or is
  // hidden left out.
  const walk = (node, out) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.textContent.trim();
      if (!text || !shown(getComputedStyle(node.parentElement))) return;
      const range = document.createRange();
      range.selectNodeContents(node);
      if ([...range.getClientRects()].some((r) => r.width > 0 && r.height > 0)) out.push(text);
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) {
      if (node.nodeType === Node.DOCUMENT_FRAGMENT_NODE) node.childNodes.forEach((c) => walk(c, out));
      return;
    }
    if (getComputedStyle(node).display === "none") return;
    pseudo(node, "::before", out);
    const children = node.shadowRoot
      ? node.shadowRoot.childNodes
      : node instanceof HTMLSlotElement
        ? node.assignedNodes({ flatten: true })
        : node.childNodes;
    children.forEach((c) => walk(c, out));
    pseudo(node, "::after", out);
  };

  const texts = [];
  walk(document.body, texts);
  const a = href && [...root.querySelectorAll("a")].find((el) => el.getAttribute("href") === href);
  let link = null;
  if (a) {
    const box = a.getBoundingClientRect();
    a.focus();
    const linkTexts = [];
    walk(a, linkTexts);
    link = { text: linkTexts.join(" "), rendered: box.width > 0 && box.height > 0, focusable: root.activeElement === a };
    a.blur();
  }
  return { texts, link };
}

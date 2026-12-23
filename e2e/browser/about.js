// Reports where the about line sits on a flow page: the one visible link to
// /about/, its line's text, and the boxes it must sit between. Scrolls the
// link into view first. Returns null until the stage's form has rendered.
(placement) => {
  const all = (root, sel, out = []) => {
    out.push(...root.querySelectorAll(sel));
    for (const el of root.querySelectorAll("*")) if (el.shadowRoot) all(el.shadowRoot, sel, out);
    return out;
  };
  const shown = (el) => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility === "visible";
  };
  const box = (el) => {
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { top: r.top, bottom: r.bottom, left: r.left, right: r.right };
  };
  const stage = all(document, "*").find((el) => el.tagName.startsWith("AK-STAGE-") && el.shadowRoot);
  if (!stage || !all(stage.shadowRoot, "form").length) return null;

  const links = all(document, 'a[href="/about/"]').filter(shown);
  const link = links[0];
  const result = { links: links.length };
  if (!link) return result;
  link.scrollIntoView({ block: "center" });

  const r = link.getBoundingClientRect();
  const x = (r.left + r.right) / 2, y = (r.top + r.bottom) / 2;
  let hit = document.elementFromPoint(x, y);
  while (hit && hit.shadowRoot) {
    const inner = hit.shadowRoot.elementFromPoint(x, y);
    if (!inner || inner === hit) break;
    hit = inner;
  }
  link.focus();
  let active = document.activeElement;
  while (active && active.shadowRoot && active.shadowRoot.activeElement) active = active.shadowRoot.activeElement;
  link.blur();

  // The line must not overlap the stage's other text or controls.
  const line = link.parentElement;
  const lr = line.getBoundingClientRect();
  const overlaps = all(stage.shadowRoot, "h1, p, label, a, input, button, select, textarea")
    .filter((el) => shown(el) && !el.contains(line) && !line.contains(el))
    .filter((el) => {
      const o = el.getBoundingClientRect();
      return o.left < lr.right - 1 && lr.left < o.right - 1 && o.top < lr.bottom - 1 && lr.top < o.bottom - 1;
    })
    .map((el) => `${el.tagName.toLowerCase()} "${el.textContent.trim().slice(0, 40)}"`);

  // WCAG contrast of the line's text and the link against the first opaque
  // background behind them; none when that is the flow's photo or unknown.
  const up = (el) => el.assignedSlot || el.parentElement || (el.getRootNode() instanceof ShadowRoot ? el.getRootNode().host : null);
  // Any CSS color (Authentik's are oklch), as sRGB bytes and alpha.
  const paint = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const rgb = (css) => {
    paint.clearRect(0, 0, 1, 1);
    paint.fillStyle = css;
    paint.fillRect(0, 0, 1, 1);
    const d = paint.getImageData(0, 0, 1, 1).data;
    return { c: [d[0], d[1], d[2]], a: d[3] / 255 };
  };
  const trace = [];
  const backdrop = (el) => {
    for (let e = el; e; e = up(e)) {
      if (e === document.body && getComputedStyle(e, "::before").backgroundImage !== "none") return null;
      const style = getComputedStyle(e);
      trace.push(`${e.tagName.toLowerCase()}.${e.className} ${style.backgroundColor} ${style.backgroundImage.slice(0, 30)}`);
      const bg = rgb(style.backgroundColor);
      if (bg.a === 1) return bg.c;
      if (style.backgroundImage !== "none") return null;
    }
    return null;
  };
  const luminance = (c) => {
    const [r, g, b] = c.map((v) => (v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const ratio = (fg, bg) => {
    const [hi, lo] = [luminance(fg), luminance(bg)].sort((x, y) => y - x);
    return Math.round(((hi + 0.05) / (lo + 0.05)) * 100) / 100;
  };
  const bg = backdrop(line);
  const contrast = bg && { text: ratio(rgb(getComputedStyle(line).color).c, bg), link: ratio(rgb(getComputedStyle(link).color).c, bg) };

  const controls = all(stage.shadowRoot, "input:not([type=hidden]), button, select, textarea").filter(shown);
  const main = all(document, "main")[0];
  Object.assign(result, {
    text: link.textContent.trim(),
    line: link.parentElement.textContent.replace(/\s+/g, " ").trim(),
    href: link.href,
    link: box(link),
    center: { x, y },
    onTop: hit === link || link.contains(hit),
    focused: active === link,
    title: box(all(stage.shadowRoot, "h1")[0]),
    control: box(controls[0]),
    main: box(main),
    overlaps,
    contrast,
    trace,
    placement,
  });
  return result;
}

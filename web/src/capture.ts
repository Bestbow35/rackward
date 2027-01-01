import { tr } from "./i18n";
// Takes a picture of a page in a same-origin frame, exactly as this browser
// draws it (decision 0132): the page's own elements and styles inside an SVG,
// painted on a canvas. No server, no headless browser, no library.

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface Shot {
  png: Blob;
  /** Everything the picture shows as text, for the last look before it is saved. */
  text: string;
  /** CSS pixels. */
  width: number;
  height: number;
}

const sleep = (ms: number) => new Promise<void>((r) => window.setTimeout(r, ms));

/** What a canvas can hold everywhere, and the largest side the server takes. */
const MAX_SIDE = 16000;
const MAX_AREA = 120e6;
/** The tallest page drawn, in CSS px. */
export const MAX_HEIGHT = 8000;

/** How far a picture of this size can be enlarged: 2 is sharp on any screen. */
export function scaleFor(width: number, height: number, want = 2): number {
  return Math.min(want, MAX_SIDE / Math.max(width, height), Math.sqrt(MAX_AREA / (width * height)));
}

/** Waits until the page has its data, its pictures, and has stopped changing. */
export async function settled(win: Window, quiet = 350, longest = 25_000): Promise<void> {
  const doc = win.document;
  const until = Date.now() + longest;
  let changed = Date.now();
  const seen = new MutationObserver(() => (changed = Date.now()));
  seen.observe(doc, { subtree: true, childList: true, characterData: true, attributes: true });
  try {
    await doc.fonts?.ready;
    while (Date.now() < until) {
      const hook = win.rackwardShowing;
      doc.querySelectorAll<HTMLImageElement>('img[loading="lazy"]').forEach((i) => (i.loading = "eager"));
      const drawn = !!doc.querySelector(".content > *");
      const waiting = [...doc.images].some((i) => !i.complete);
      if (!hook || hook.busy() > 0 || !drawn || waiting) changed = Date.now();
      else if (Date.now() - changed >= quiet) return;
      await sleep(60);
    }
    if (!doc.querySelector(".content > *")) throw new Error(tr("The page could not be drawn."));
  } finally {
    seen.disconnect();
  }
}

/** How much taller the frame must be to show the whole page. */
export function hidden(win: Window): number {
  const c = win.document.querySelector<HTMLElement>(".content");
  const root = win.document.documentElement;
  return Math.max(c ? c.scrollHeight - c.clientHeight : 0, root.scrollHeight - win.innerHeight, 0);
}

/** Where an element is in the frame, with some room around it. */
export function boxOf(win: Window, selector: string, room = 16): Box | null {
  const el = win.document.querySelector(selector);
  if (!el) return null;
  const r = el.getBoundingClientRect();
  const x = Math.max(0, Math.floor(r.left - room));
  const y = Math.max(0, Math.floor(r.top - room));
  return { x, y, width: Math.min(win.innerWidth, Math.ceil(r.right + room)) - x, height: Math.min(win.innerHeight, Math.ceil(r.bottom + room)) - y };
}

const files = new Map<string, Promise<string>>();

/** A file of this server as a data: address; an SVG can't load anything itself. */
function inlined(url: string): Promise<string> {
  let p = files.get(url);
  if (!p) {
    p = fetch(url, { credentials: "same-origin" }).then(async (r) => {
      if (!r.ok) throw new Error(`${url}: ${r.status}`);
      const b = await r.blob();
      return new Promise<string>((resolve, reject) => {
        const f = new FileReader();
        f.onload = () => resolve(String(f.result));
        f.onerror = () => reject(new Error(url));
        f.readAsDataURL(b);
      });
    });
    p.catch(() => files.delete(url));
    files.set(url, p);
  }
  return p;
}

/** The page's styles as written: the parsed ones lose shorthands with var() in them. */
async function styles(doc: Document): Promise<string> {
  const out = await Promise.all(
    [...doc.querySelectorAll<HTMLStyleElement | HTMLLinkElement>('style, link[rel="stylesheet"]')].map((el) =>
      el.nodeName.toLowerCase() === "style" ? (el.textContent ?? "") : fetch((el as HTMLLinkElement).href, { credentials: "same-origin" }).then((r) => r.text()),
    ),
  );
  return out.join("\n");
}

// XML can't hold these at all.
const badXML = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/g;
const inUrl = /url\((["']?)(?!data:|#)([^"')]+)\1\)/g;

/** Firefox leaves the system's checkboxes and list arrows out of an SVG, so there they are drawn. */
function drawControl(a: HTMLInputElement | HTMLSelectElement, b: HTMLElement) {
  const st = a.ownerDocument.defaultView!.getComputedStyle(a);
  if (st.appearance === "none") return;
  const r = { w: a.offsetWidth, h: a.offsetHeight };
  const svg = (w: number, h: number, inner: string) => `url("data:image/svg+xml,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}">${inner}</svg>`)}")`;
  const set = (o: Record<string, string>) => Object.entries(o).forEach(([k, v]) => b.style.setProperty(k, v, "important"));
  const size = { appearance: "none", "box-sizing": "border-box", width: `${r.w}px`, height: `${r.h}px` };
  if (a.nodeName.toLowerCase() === "select") {
    if ((a as HTMLSelectElement).multiple) return;
    const arrow = svg(10, 6, `<path d="M1 1l4 4 4-4" fill="none" stroke="${st.color}" stroke-width="1.5"/>`);
    set({ ...size, "background-image": arrow, "background-repeat": "no-repeat", "background-position": "right 6px center", "background-size": "10px 6px" });
    return;
  }
  const x = a as HTMLInputElement;
  const on = x.disabled ? "#9aa3b2" : st.accentColor === "auto" ? "#0060df" : st.accentColor;
  const round = x.type === "radio";
  const box = (fill: string, line: string) => (round ? `<circle cx="8" cy="8" r="7" fill="${fill}" stroke="${line}"/>` : `<rect x="1" y="1" width="14" height="14" rx="2.5" fill="${fill}" stroke="${line}"/>`);
  const mark = round ? `<circle cx="8" cy="8" r="3" fill="#fff"/>` : `<path d="M4 8.2l2.7 2.7L12 5.4" fill="none" stroke="#fff" stroke-width="2"/>`;
  const off = st.colorScheme.includes("dark") ? "#2b2a33" : "#fff";
  set({ ...size, border: "0", "background-color": "transparent", "background-size": "100% 100%", "background-image": svg(16, 16, x.checked ? box(on, on) + mark : box(off, "#8f8f9d")) });
}

/** A copy of the page's body that looks the same without scripts or a server. */
async function copyOf(doc: Document): Promise<HTMLElement> {
  const from = [...doc.body.querySelectorAll<HTMLElement>("*")];
  const body = doc.body.cloneNode(true) as HTMLElement;
  const to = [...body.querySelectorAll<HTMLElement>("*")];
  const jobs: Promise<void>[] = [];
  const base = doc.location.href;
  const undrawn = CSS.supports("-moz-appearance", "none");
  const shift = (el: HTMLElement, x: number, y: number) => el.style?.setProperty("translate", `${-x}px ${-y}px`);
  from.forEach((a, i) => {
    const b = to[i]!;
    const tag = a.nodeName.toLowerCase();
    // What a person typed or picked is not in the markup.
    if (tag === "input") {
      const x = a as HTMLInputElement;
      if (x.type === "checkbox" || x.type === "radio") x.checked ? b.setAttribute("checked", "") : b.removeAttribute("checked");
      else if (x.type !== "password" && x.type !== "file") b.setAttribute("value", x.value);
    } else if (tag === "textarea") b.textContent = (a as HTMLTextAreaElement).value;
    else if (tag === "option") (a as HTMLOptionElement).selected ? b.setAttribute("selected", "") : b.removeAttribute("selected");
    else if (tag === "img") {
      const src = (a as HTMLImageElement).currentSrc || (a as HTMLImageElement).src;
      for (const k of ["srcset", "sizes", "loading", "decoding"]) b.removeAttribute(k);
      b.removeAttribute("src");
      if ((a as HTMLImageElement).naturalWidth > 0 && src) jobs.push(src.startsWith("data:") ? Promise.resolve(b.setAttribute("src", src)) : inlined(src).then((d) => b.setAttribute("src", d)));
    } else if (tag === "image") {
      const src = a.getAttribute("href") ?? a.getAttribute("xlink:href") ?? "";
      if (src && !src.startsWith("data:")) jobs.push(inlined(new URL(src, base).href).then((d) => b.setAttribute("href", d)));
    } else if (tag === "canvas") {
      const img = doc.createElement("img");
      img.src = (a as HTMLCanvasElement).toDataURL();
      img.className = a.className;
      img.style.cssText = a.style.cssText;
      b.replaceWith(img);
    }
    if (undrawn && (tag === "select" || (tag === "input" && /^(checkbox|radio)$/.test((a as HTMLInputElement).type)))) drawControl(a as HTMLInputElement, b);
    const css = b.getAttribute("style");
    if (css?.includes("url(")) {
      const all = [...css.matchAll(inUrl)];
      jobs.push(
        Promise.all(all.map((m) => inlined(new URL(m[2]!, base).href))).then((ds) => {
          let n = 0;
          b.setAttribute("style", css.replace(inUrl, () => `url("${ds[n++]}")`));
        }),
      );
    }
    if (a.scrollTop || a.scrollLeft) for (const c of b.children) shift(c as HTMLElement, a.scrollLeft, a.scrollTop);
    for (const k of ["title", "href", "autofocus", "onclick"]) if (tag !== "use" && tag !== "image") b.removeAttribute(k);
  });
  await Promise.all(jobs);
  body.querySelectorAll("script, noscript, iframe, video, audio, object, embed, link, meta").forEach((x) => x.remove());
  return body;
}

/** Everything a page shows as text, with what is in its fields. */
export function textOf(el: HTMLElement): string {
  const fields = [...el.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input, textarea")].flatMap((f) => [f.value, f.placeholder]);
  const drawn = [...el.querySelectorAll("svg text, option")].map((t) => t.textContent ?? "");
  return [el.innerText, ...fields, ...drawn].join("\n");
}

function load(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error(tr("This browser could not draw the picture.")));
    img.src = url;
  });
}

/** An SVG as a PNG: all of it, or the box. */
export async function paint(svg: string, box: Box, scale: number): Promise<Blob> {
  const img = await load("data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg));
  await img.decode().catch(() => undefined);
  const c = document.createElement("canvas");
  c.width = Math.max(1, Math.round(box.width * scale));
  c.height = Math.max(1, Math.round(box.height * scale));
  const ctx = c.getContext("2d");
  if (!ctx) throw new Error(tr("This browser can't draw pictures."));
  const draw = () => {
    ctx.setTransform(scale, 0, 0, scale, -box.x * scale, -box.y * scale);
    ctx.drawImage(img, 0, 0);
  };
  draw();
  if (/^((?!chrome|android).)*safari/i.test(navigator.userAgent)) {
    await sleep(300); // Safari paints pictures within the picture only the second time
    draw();
  }
  return new Promise((resolve, reject) => c.toBlob((b) => (b ? resolve(b) : reject(new Error(tr("The picture is too big for this browser.")))), "image/png"));
}

/** A picture of what the frame shows now, or of the box in it. */
export async function shoot(win: Window, box?: Box | null, selector?: string): Promise<Shot> {
  const doc = win.document;
  const root = doc.documentElement;
  const width = win.innerWidth;
  const height = win.innerHeight;
  const [css, body] = await Promise.all([styles(doc), copyOf(doc)]);
  const html = doc.createElement("html");
  for (const { name, value } of root.attributes) if (/^(class|lang|style|data-)/.test(name)) html.setAttribute(name, value);
  html.append(body);
  // The stylesheet's :root is the <svg> here, so it carries what <html> does.
  const svg = document.implementation.createDocument("http://www.w3.org/2000/svg", "svg", null);
  const s = svg.documentElement;
  for (const { name, value } of root.attributes) if (/^(class|style|data-)/.test(name)) s.setAttribute(name, value);
  s.setAttribute("width", String(width));
  s.setAttribute("height", String(height));
  s.setAttribute("viewBox", `0 0 ${width} ${height}`);
  const style = svg.createElementNS("http://www.w3.org/2000/svg", "style");
  // A blur of what is behind (backdrop-filter) is painted in the wrong place inside an SVG: the panels are nearly solid without it.
  style.textContent = css + "\nsvg:root{overflow:hidden}foreignObject>html{display:block;height:100%}*{backdrop-filter:none!important}";
  const fo = svg.createElementNS("http://www.w3.org/2000/svg", "foreignObject");
  for (const [k, v] of Object.entries({ x: "0", y: "0", width: "100%", height: "100%" })) fo.setAttribute(k, v);
  fo.append(svg.importNode(html, true));
  s.append(style, fo);
  const text = new XMLSerializer().serializeToString(svg).replace(badXML, "");
  const b = box ?? { x: 0, y: 0, width, height };
  const png = await paint(text, b, scaleFor(b.width, b.height));
  const shown = (selector && doc.querySelector<HTMLElement>(selector)) || doc.body;
  return { png, text: textOf(shown), width: b.width, height: b.height };
}

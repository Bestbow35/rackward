// UI size (decision 0064): every length in the stylesheet is written in px and
// built as a multiple of var(--px), which is 1px unless the screen is very
// large or the person chose a bigger UI. At 1px the result is the same as the
// plain px value. Canvases whose drawing is laid out in JS (the map, racks,
// floor plans) set --px back to 1px, so their sizes keep matching that code.
//
// Left as they are: 1px and smaller (hairlines stay crisp), anything in url(),
// and media queries, which can't read custom properties.

const PX = /(^|[^\w.-])(-?(?:\d+\.?\d*|\.\d+))px\b/g;

export function scalePx(value: string): string {
  if (!value.includes("px") || value.includes("url(")) return value;
  return value.replace(PX, (whole, before: string, n: string) =>
    Math.abs(parseFloat(n)) <= 1 ? whole : `${before}calc(${n} * var(--px))`,
  );
}

/** The part of a PostCSS plugin this needs (postcss comes with Vite; no import, no dependency). */
interface Plugin {
  postcssPlugin: string;
  Declaration(decl: { prop: string; value: string }): void;
}

export default function pxScale(): Plugin {
  return {
    postcssPlugin: "rackward-px-scale",
    Declaration(decl) {
      if (decl.prop === "--px") return;
      const v = scalePx(decl.value);
      if (v !== decl.value) decl.value = v;
    },
  };
}
pxScale.postcss = true;

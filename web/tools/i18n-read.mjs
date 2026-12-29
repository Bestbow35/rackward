// The texts a source file asks t (or tr), tc, tn and rich for. They're written out as plain strings, so a pattern finds them.
const STR = String.raw`("(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|` + "`(?:[^`\\\\$]|\\\\.)*`)";
const calls = {
  t: new RegExp(String.raw`(?<![\w.$])(?:tr?|rich)\(\s*` + STR, "g"),
  tc: new RegExp(String.raw`(?<![\w.$])tc\(\s*` + STR + String.raw`\s*,\s*` + STR, "g"),
  tn: new RegExp(String.raw`(?<![\w.$])tn\((?:[^"'` + "`" + String.raw`]*?),\s*` + STR + String.raw`\s*,\s*` + STR, "g"),
};
/** Calls whose text isn't written out, which the tool can't see. */
const built = new RegExp(String.raw`(?<![\w.$])(?:tr?|rich)\(\s*(?!\s|` + STR + String.raw`)[^)]{0,60}`, "g");

const value = (lit) =>
  JSON.parse(lit[0] === '"' ? lit : `"${lit.slice(1, -1).replace(/\\([`'$])/g, "$1").replace(/(?<!\\)"/g, '\\"').replace(/\n/g, "\\n")}"`);
const code = (src) => src.replace(/^\s*(?:\/\/|\*|\/\*).*$/gm, "");

export function textsIn(src) {
  const s = code(src);
  return [
    ...[...s.matchAll(calls.t)].map((m) => ({ key: value(m[1]), counted: false })),
    ...[...s.matchAll(calls.tc)].map((m) => ({ key: `${value(m[1])}::${value(m[2])}`, counted: false })),
    ...[...s.matchAll(calls.tn)].map((m) => ({ key: value(m[2]), counted: true })),
  ];
}

export const builtIn = (src) => [...code(src).matchAll(built)].map((m) => m[0]);

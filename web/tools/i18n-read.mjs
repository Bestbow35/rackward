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

// The notification choices are fixed texts in internal/alert/topics.go. Read them
// there so the web client doesn't have to keep a second list of topics.
export function alertTextsIn(src) {
  const keys = new Set();
  const categories = src.match(/var Categories = \[\]Category\{([\s\S]*?)\n[ \t]*\}/)?.[1] ?? "";
  for (const [, , label, help] of categories.matchAll(new RegExp("\\{" + STR + ",\\s*" + STR + ",\\s*" + STR, "g"))) {
    keys.add(value(label));
    keys.add(value(help));
  }
  const topics = src.match(/var Topics = \[\]Topic\{([\s\S]*?)\n[ \t]*\}/)?.[1] ?? "";
  const labels = new Map();
  const early = [];
  for (const entry of topics.split(/\{ID:\s*/).slice(1)) {
    const id = entry.split(",")[0].trim();
    const fields = Object.fromEntries([...entry.matchAll(new RegExp("\\b(Label|Help|Needs|EarlyOf):\\s*" + STR, "g"))].map(([, name, v]) => [name, value(v)]));
    for (const text of [fields.Label, fields.Help, fields.Needs]) if (text) keys.add(text);
    labels.set(id, fields.Label);
    if (fields.EarlyOf) early.push([JSON.stringify(fields.EarlyOf), fields.Label]);
  }
  // An incident shows both labels as one sentence (internal/api/alerts.go).
  for (const [parent, label] of early) {
    if (labels.has(parent) && label) keys.add(`${labels.get(parent)}: ${label[0].toLowerCase()}${label.slice(1)}`);
  }
  return [...keys].map((text) => `alert topic::${text}`);
}

// Token permissions are described by the server, sometimes across several Go
// string literals. Key the translation by the full text so a changed permission
// is shown as sent until the translation catches up.
export function tokenScopeTextsIn(src) {
  const scopes = src.match(/var tokenScopes = \[\]TokenScope\{([\s\S]*?)\n\}/)?.[1] ?? "";
  const fields = new RegExp(String.raw`\b(?:Label|About):\s*(${STR}(?:\s*\+\s*${STR})*)\s*(?=[,}])`, "g");
  return [...scopes.matchAll(fields)].map(([, expression]) => {
    const text = [...expression.matchAll(new RegExp(STR, "g"))].map(([part]) => value(part)).join("");
    return `token scope::${text}`;
  });
}

// English messages emitted by collectors with no format arguments. Messages with
// variable parts have their own templates in collectorText and sourceDiagnostic.
export function collectorTextsIn(src) {
  const calls = /\b(?:errors\.New|fmt\.Errorf|Warnf)\(\s*("(?:[^"\\\n]|\\.)*")\s*\)/g;
  return [...code(src).matchAll(calls)]
    .map(([, literal]) => value(literal))
    .filter((text) => text.includes(" "))
    .map((text) => `collector::${text}`);
}

// The Sources form and the guides alongside it come from internal/sources.
// Read only the prose fields. In particular, never extract Code, Options or Default.
export function sourceTextsIn(guides, forms) {
  const keys = new Set();
  const quoted = String.raw`"(?:[^"\\\n]|\\.)*"`;
  const literals = (s) => [...s.matchAll(new RegExp(quoted, "g"))].map(([part]) => value(part));
  const fields = new RegExp(String.raw`\b(Label|Help|Short|Adds|Text|Title|Intro|Check|Doc|Placeholder):\s*(${quoted}(?:\s*\+\s*${quoted})*)`, "g");
  const src = code(guides + "\n" + forms);
  for (const [, field, expression] of src.matchAll(fields)) {
    const text = literals(expression).join("");
    if (field !== "Placeholder" || text.includes(" ")) keys.add(text);
  }
  const lists = new RegExp(String.raw`\b(?:Needs|Tips):\s*\[\]string\{((?:\s*${quoted}\s*,?)*)\s*\}`, "g");
  for (const [, list] of src.matchAll(lists))
    for (const text of literals(list)) keys.add(text);
  const shared = guides.match(new RegExp(String.raw`\bstepTest\s*=\s*(${quoted})`));
  if (shared) keys.add(value(shared[1]));
  const tips = forms.match(/func addressTips\b([\s\S]*?)\n\}/)?.[1] ?? "";
  for (const text of literals(tips)) if (text.includes(" ")) keys.add(text);
  return [...keys].map((text) => `source::${text}`);
}

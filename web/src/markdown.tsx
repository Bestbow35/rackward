// A small Markdown renderer for notes, runbooks and the recovery plan (M22,
// decision 0037). It builds React elements, never HTML, so nothing in a note
// can run on the page. Links open only http(s), mailto and in-app (#/) ones.
// The subset: ATX headings, paragraphs, **bold**, *italic*, `code`, links,
// lists (nested, numbered, tasks), > quotes, fenced code, tables, rules.
import { Fragment, type ReactNode } from "react";

type Block =
  | { kind: "p"; text: string }
  | { kind: "h"; level: number; text: string }
  | { kind: "li"; depth: number; ordered: boolean; num: string; task: -1 | 0 | 1; text: string }
  | { kind: "code"; lines: string[] }
  | { kind: "quote"; inner: Block[] }
  | { kind: "hr" }
  | { kind: "table"; rows: string[][] };

const reHeading = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const reItem = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const reTableSep = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

function isRule(line: string): boolean {
  const s = line.trim().replace(/ /g, "");
  return s.length >= 3 && /^(-+|\*+|_+)$/.test(s);
}

function splitRow(line: string): string[] {
  let s = line.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  const cells: string[] = [];
  let cur = "";
  for (let i = 0; i < s.length; i++) {
    if (s[i] === "\\" && s[i + 1] === "|") {
      cur += "|";
      i++;
    } else if (s[i] === "|") {
      cells.push(cur.trim());
      cur = "";
    } else cur += s[i];
  }
  cells.push(cur.trim());
  return cells;
}

function indent(s: string): number {
  let n = 0;
  for (const c of s) {
    if (c === " ") n++;
    else if (c === "\t") n += 4;
    else break;
  }
  return n;
}

export function parseBlocks(src: string): Block[] {
  const lines = src.replace(/\r\n/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ kind: "p", text: para.join(" ") });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const ln = lines[i] ?? "";
    const t = ln.trim();
    const last = out[out.length - 1];
    if (t.startsWith("```") || t.startsWith("~~~")) {
      flush();
      const fence = t.slice(0, 3);
      const code: string[] = [];
      for (i++; i < lines.length && !(lines[i] ?? "").trim().startsWith(fence); i++) code.push((lines[i] ?? "").replace(/\s+$/, ""));
      out.push({ kind: "code", lines: code });
    } else if (t === "") {
      flush();
    } else if (reHeading.test(ln)) {
      flush();
      const m = reHeading.exec(ln)!;
      out.push({ kind: "h", level: m[1]!.length, text: m[2] ?? "" });
    } else if (isRule(ln) && para.length === 0) {
      out.push({ kind: "hr" });
    } else if (t.startsWith("|") && i + 1 < lines.length && reTableSep.test(lines[i + 1] ?? "")) {
      flush();
      const rows = [splitRow(ln)];
      for (i += 2; i < lines.length && (lines[i] ?? "").trim().startsWith("|"); i++) rows.push(splitRow(lines[i] ?? ""));
      i--;
      out.push({ kind: "table", rows });
    } else if (t.startsWith(">")) {
      flush();
      const q: string[] = [];
      for (; i < lines.length && (lines[i] ?? "").trim().startsWith(">"); i++) q.push((lines[i] ?? "").trim().replace(/^>\s?/, ""));
      i--;
      out.push({ kind: "quote", inner: parseBlocks(q.join("\n")) });
    } else if (reItem.test(ln)) {
      flush();
      const m = reItem.exec(ln)!;
      let text = m[3] ?? "";
      let task: -1 | 0 | 1 = -1;
      if (text.startsWith("[ ] ")) (task = 0), (text = text.slice(4));
      else if (/^\[[xX]\] /.test(text)) (task = 1), (text = text.slice(4));
      const marker = m[2] ?? "-";
      out.push({ kind: "li", depth: Math.floor(indent(m[1] ?? "") / 2), ordered: /\d/.test(marker), num: marker.replace(/[.)]$/, ""), task, text });
    } else if (last?.kind === "li" && para.length === 0 && indent(ln) >= 2) {
      last.text += " " + t;
    } else para.push(t);
  }
  flush();
  return out;
}

/** A link's address if it's one the page may open, else "". */
export function safeHref(url: string): string {
  const u = url.trim();
  if (/^https?:\/\//i.test(u) || /^mailto:/i.test(u) || u.startsWith("#/")) return u;
  return "";
}

function findLink(s: string): { text: string; url: string; len: number } | null {
  let depth = 0;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === "[") depth++;
    else if (s[i] === "]") {
      depth--;
      if (depth === 0) {
        if (s[i + 1] !== "(") return null;
        const j = s.indexOf(")", i + 2);
        if (j < 0) return null;
        const url = s.slice(i + 2, j).trim().split(/\s+/)[0] ?? "";
        return { text: s.slice(1, i), url, len: j + 1 };
      }
    }
  }
  return null;
}

const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);

/** Inline Markdown → React nodes. */
export function inline(s: string, keyBase = "i"): ReactNode[] {
  const out: ReactNode[] = [];
  let buf = "";
  let k = 0;
  const key = () => `${keyBase}-${k++}`;
  const flush = () => {
    if (buf) out.push(buf);
    buf = "";
  };
  for (let i = 0; i < s.length; i++) {
    const c = s[i]!;
    if (c === "\\" && i + 1 < s.length && "\\`*_{}[]()#+-.!|<>~".includes(s[i + 1]!)) {
      buf += s[i + 1];
      i++;
    } else if (c === "`") {
      const j = s.indexOf("`", i + 1);
      if (j < 0) {
        buf += c;
        continue;
      }
      flush();
      out.push(<code key={key()}>{s.slice(i + 1, j)}</code>);
      i = j;
    } else if ((c === "*" || c === "_") && s[i + 1] === c) {
      const end = s.indexOf(c + c, i + 2);
      if (end < 0) {
        buf += c + c;
        i++;
        continue;
      }
      flush();
      out.push(<strong key={key()}>{inline(s.slice(i + 2, end), key())}</strong>);
      i = end + 1;
    } else if ((c === "*" || (c === "_" && !isWord(s[i - 1]))) && s[i + 1] !== " ") {
      let end = -1;
      for (let j = i + 1; j < s.length; j++) {
        if (s[j] === c && s[j + 1] !== c && s[j - 1] !== " " && (c === "*" || !isWord(s[j + 1]))) {
          end = j;
          break;
        }
      }
      if (end < 0) {
        buf += c;
        continue;
      }
      flush();
      out.push(<em key={key()}>{inline(s.slice(i + 1, end), key())}</em>);
      i = end;
    } else if (c === "!" && s[i + 1] === "[") {
      const l = findLink(s.slice(i + 1));
      if (!l) {
        buf += c;
        continue;
      }
      buf += `[image: ${l.text}]`;
      i += l.len;
    } else if (c === "[") {
      const l = findLink(s.slice(i));
      if (!l) {
        buf += c;
        continue;
      }
      flush();
      const h = safeHref(l.url);
      const kids = inline(l.text, key());
      out.push(
        h ? (
          <a key={key()} href={h} {...(h.startsWith("#") ? {} : { target: "_blank", rel: "noopener noreferrer" })}>
            {kids}
          </a>
        ) : (
          <Fragment key={key()}>{kids}</Fragment>
        ),
      );
      i += l.len - 1;
    } else if (c === "<" && /^<https?:\/\/[^>\s]+>/.test(s.slice(i))) {
      const j = s.indexOf(">", i);
      const url = s.slice(i + 1, j);
      flush();
      out.push(
        <a key={key()} href={url} target="_blank" rel="noopener noreferrer">
          {url}
        </a>,
      );
      i = j;
    } else buf += c;
  }
  flush();
  return out;
}

function headingId(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-|-$/g, "");
}

function renderBlocks(bs: Block[], prefix: string): ReactNode[] {
  const out: ReactNode[] = [];
  for (let i = 0; i < bs.length; i++) {
    const b = bs[i]!;
    const key = `${prefix}${i}`;
    if (b.kind === "li") {
      // A run of items becomes nested lists.
      const run: Extract<Block, { kind: "li" }>[] = [];
      while (i < bs.length && bs[i]!.kind === "li") run.push(bs[i++] as Extract<Block, { kind: "li" }>);
      i--;
      out.push(<Fragment key={key}>{renderList(run, 0, key)}</Fragment>);
      continue;
    }
    switch (b.kind) {
      case "p":
        out.push(<p key={key}>{inline(b.text, key)}</p>);
        break;
      case "h": {
        const H = `h${Math.min(6, b.level)}` as "h1";
        out.push(
          <H key={key} id={headingId(b.text)}>
            {inline(b.text, key)}
          </H>,
        );
        break;
      }
      case "code":
        out.push(
          <pre key={key} className="md-code">
            <code>{b.lines.join("\n")}</code>
          </pre>,
        );
        break;
      case "quote":
        out.push(<blockquote key={key}>{renderBlocks(b.inner, key + "q")}</blockquote>);
        break;
      case "hr":
        out.push(<hr key={key} />);
        break;
      case "table": {
        const [head = [], ...rows] = b.rows;
        out.push(
          <div key={key} className="md-table">
            <table className="tbl">
              <thead>
                <tr>
                  {head.map((c, j) => (
                    <th key={j}>{inline(c, `${key}h${j}`)}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((r, ri) => (
                  <tr key={ri}>
                    {head.map((_, j) => (
                      <td key={j}>{inline(r[j] ?? "", `${key}r${ri}c${j}`)}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>,
        );
        break;
      }
    }
  }
  return out;
}

function renderList(items: Extract<Block, { kind: "li" }>[], depth: number, key: string): ReactNode {
  const groups: ReactNode[] = [];
  let i = 0;
  const ordered = items[0]?.ordered ?? false;
  const start = ordered ? Number(items[0]?.num) || 1 : undefined;
  while (i < items.length) {
    const it = items[i]!;
    const kids: Extract<Block, { kind: "li" }>[] = [];
    let j = i + 1;
    while (j < items.length && items[j]!.depth > Math.max(depth, it.depth)) kids.push(items[j++]!);
    groups.push(
      <li key={`${key}-${i}`} className={it.task >= 0 ? "md-task" : undefined}>
        {it.task >= 0 && <input type="checkbox" checked={it.task === 1} readOnly disabled aria-label={it.task === 1 ? "done" : "to do"} />}
        {inline(it.text, `${key}-${i}`)}
        {kids.length > 0 && renderList(kids, depth + 1, `${key}-${i}n`)}
      </li>,
    );
    i = j;
  }
  return ordered ? <ol start={start}>{groups}</ol> : <ul>{groups}</ul>;
}

/** Renders Markdown as React elements. */
export function Markdown({ text, className }: { text: string; className?: string }) {
  return <div className={`md ${className ?? ""}`}>{renderBlocks(parseBlocks(text), "b")}</div>;
}

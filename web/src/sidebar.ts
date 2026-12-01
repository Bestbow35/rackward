// The order of the sidebar's tabs (decision 0044): saved as it is shown.
import { fixedPage, groups, pageInfo, pages, type NavPage, type PageGroup, type PageInfo } from "./pages";

/** The saved tabs in their order, without any this version no longer has, and
 *  without the page that has its own place at the bottom. */
export function knownTabs(list: string[]): NavPage[] {
  return [...new Set(list)].filter((p) => pageInfo(p) && p !== fixedPage) as NavPage[];
}

const usual = (p: NavPage) => pages.findIndex((x) => x.page === p);
const groupOf = (p: NavPage) => pageInfo(p)!.group;

export function usualOrder(list: NavPage[]): NavPage[] {
  return [...list].sort((a, b) => usual(a) - usual(b));
}

/** Pin a tab: with its group, in the usual place there, never splitting another group. */
export function insertTab(list: NavPage[], p: NavPage): NavPage[] {
  const out = list.filter((x) => x !== p);
  const group = groupOf(p);
  const mates = out.filter((x) => groupOf(x) === group);
  let at: number;
  if (mates.length > 0) {
    const later = mates.find((x) => usual(x) > usual(p));
    at = later ? out.indexOf(later) : out.indexOf(mates[mates.length - 1]!) + 1;
  } else {
    // Before the first run of a group that usually comes after this one.
    const i = out.findIndex(
      (x, i) => groups.indexOf(groupOf(x)) > groups.indexOf(group) && (i === 0 || groupOf(out[i - 1]!) !== groupOf(x)),
    );
    at = i < 0 ? out.length : i;
  }
  out.splice(at, 0, p);
  return out;
}

/** Put a tab before or after another one. */
export function placeTab(list: NavPage[], p: NavPage, target: NavPage, after: boolean): NavPage[] {
  if (p === target || !list.includes(p) || !list.includes(target)) return list;
  const out = list.filter((x) => x !== p);
  out.splice(out.indexOf(target) + (after ? 1 : 0), 0, p);
  return out;
}

export interface Row {
  page: PageInfo;
  /** The heading that starts here. */
  heading?: PageGroup;
}

/** The tabs in the order given, with each group's heading above its largest run
 *  of them (the first, if two are as large): a tab moved elsewhere sits where
 *  it was put, and the headings stay. extra: a page open but not pinned. */
export function layoutTabs(tabs: PageInfo[], extra?: PageInfo): Row[] {
  const runs: PageInfo[][] = [];
  for (const t of tabs) {
    const last = runs[runs.length - 1];
    if (last && last[0]!.group === t.group) last.push(t);
    else runs.push([t]);
  }
  const headed = new Map<PageGroup, PageInfo[]>();
  for (const r of runs) {
    const g = r[0]!.group;
    if (r.length > (headed.get(g)?.length ?? 0)) headed.set(g, r);
  }
  const title = (g: PageGroup) => (g === "Overview" ? undefined : g);
  const rows: Row[] = runs.flatMap((r) =>
    r.map((page, i) => ({ page, heading: i === 0 && headed.get(page.group) === r ? title(page.group) : undefined })),
  );
  if (extra) {
    // At the end of its group's tabs; a group with none gets its own place.
    const run = headed.get(extra.group);
    if (run) rows.splice(rows.findIndex((x) => x.page === run[run.length - 1]) + 1, 0, { page: extra });
    else if (extra.group === "Overview") rows.unshift({ page: extra });
    else rows.push({ page: extra, heading: title(extra.group) });
  }
  return rows;
}

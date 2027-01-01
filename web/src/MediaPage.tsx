// Media page (M6b, decisions 0012, 0086, 0087): the media stack as the route a request takes. The tiles say how much
// is on its way, the diagram where it is and which app is in trouble, the list what to do about each. Refetches
// after every media round (SSE "media"). A second view, #/media/library, counts, sizes and compares what the apps
// hold (decision 0046, MediaLibrary.tsx).
import { tr } from "./i18n";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, HttpError, type HomeTile, type MediaDTO, type MediaLibraryDTO } from "./api";
import { AppPanel } from "./MediaApp";
import { FlowBoard, MediaTiles } from "./MediaFlowView";
import { appsAt, at, buildFlow, inFlight, KIND, type NodeId, type Tile } from "./mediaFlow";
import { appIcons, appLinks } from "./mediaIcons";
import { shown, type Show } from "./mediaList";
import { nameIn, plural } from "./mediaNames";
import { MediaLibrary } from "./MediaLibrary";
import { MediaRequests } from "./MediaRequests";
import { MediaSetup } from "./MediaSetup";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, navigate, useViewState } from "./route";
import { readLate, sinceText, timeAgo } from "./time";
import { useStream } from "./useStream";
import { useCanEdit } from "./role";

export function MediaPage({ open, add, url, setup, demo, onLoggedOut }: {
  open?: string;
  /** Open setup with this app's form, at url (from a Home card; decision 0079). */
  add?: string;
  url?: string;
  /** "Set up apps" is open. */
  setup: boolean;
  demo: boolean;
  onLoggedOut: () => void;
}) {
  const [m, setM] = useState<MediaDTO | null>(null);
  const [err, setErr] = useState("");
  const edits = useCanEdit();
  const [lib, setLib] = useState<MediaLibraryDTO | null>(null);
  const [tiles, setTiles] = useState<HomeTile[]>([]);
  const library = open === "library";
  const [tick, setTick] = useState(0); // the library view reads again
  const load = useCallback(() => {
    api
      .media(document.visibilityState === "visible")
      .then((x) => (setM(x), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  // Back on this tab: what it shows may be a minute old, so ask at once.
  useEffect(() => {
    const seen = () => document.visibilityState === "visible" && load();
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, [load]);
  // The folder cards take their sizes from the library read; without one they just say "library".
  useEffect(() => {
    api
      .mediaLibrary()
      .then(setLib)
      .catch(() => setLib(null));
  }, [tick]);
  // Each app wears the icon of its Home card, and opens at that card's address.
  useEffect(() => {
    api
      .home()
      .then((h) => setTiles(h.tiles))
      .catch(() => setTiles([]));
  }, []);
  const again = useCallback(() => (load(), setTick((n) => n + 1)), [load]);
  // A cycle brings new NAS sizes.
  const stream = useStream({ onEvents: load, onCycle: () => setTick((n) => n + 1), onMedia: again, onError: () => undefined });

  const apps = m?.apps ?? [];
  const down = apps.filter((a) => a.status === "down");
  return (
    <div className="page">
      <PageBar stream={stream} current="media" />
      <main className="page-body">
        <PageHeader
          title={tr("Media")}
          sub={
            m && apps.length > 0 ? (
              <>
                {plural(apps.length, "app")}
                {" · "}
                {down.length > 0 ? <span className="bad">{tr("{value} down", { value: down.map((a) => nameIn(apps, a.name)).join(", ") })}</span> : apps.some((a) => a.kind === "custom") ? tr("none down") : tr("all answering")}
                {m.at && <ReadAgo at={m.at} every={m.every_s ?? 60} />}
              </>
            ) : (
              tr("Follow a request from your request app to the screen.")
            )
          }
        >
          {edits && <button onClick={() => (setup ? closeTo({ page: "media", id: open }) : navigate({ page: "media", id: open, setup: true }))} aria-expanded={setup}>
            {setup ? tr("Close setup") : tr("Set up apps")}
          </button>}
        </PageHeader>
        {!edits && m !== null && apps.length === 0 && <p className="muted">{tr("No media apps are set up yet.")}</p>}
        {edits && (setup || (m !== null && apps.length === 0)) && <MediaSetup demo={demo} prefill={add ? { kind: add, url: url ?? "" } : undefined} onChanged={again} />}
        {err && <p className="error">{err}</p>}
        {!m && !err && <p className="muted">{tr("Loading…")}</p>}
        {apps.length > 0 && (
          <span className="seg ml-views" role="group" aria-label={tr("Which view")}>
            <button aria-pressed={!library} onClick={() => navigate({ page: "media", setup })}>
              {tr("Requests")}
            </button>
            <button aria-pressed={library} onClick={() => navigate({ page: "media", id: "library", setup })}>
              {tr("Library & storage")}
            </button>
          </span>
        )}
        {library && apps.length > 0 && <MediaLibrary tick={tick} onChanged={load} onLoggedOut={onLoggedOut} />}
        {!library && apps.length > 0 && m && <Flow m={m} lib={lib} tiles={tiles} open={open} />}
      </main>
    </div>
  );
}

/** How old the figures are, counting on by itself: when reading stops, it says so instead of staying at "just now". */
function ReadAgo({ at, every }: { at: string; every: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    setNow(Date.now());
    const t = window.setInterval(() => setNow(Date.now()), 5000);
    return () => window.clearInterval(t);
  }, [at]);
  const old = readLate(at, every, now);
  return (
    <>
      {" · "}
      <span className={old ? "bad" : undefined}>{old ? tr("not read since {sinceText}, so this may be out of date", { sinceText: sinceText(at) }) : tr("read {timeAgo}", { timeAgo: timeAgo(at, now) })}</span>
    </>
  );
}

const motionOK = () => !window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
const scrollTo = (el: Element | null, block: ScrollLogicalPosition = "start") => el?.scrollIntoView({ block, behavior: motionOK() ? "smooth" : "auto" });

/** The tiles, the diagram, a clicked app's details and the requests. The open request is in the URL. */
function Flow({ m, lib, tiles, open }: { m: MediaDTO; lib: MediaLibraryDTO | null; tiles: HomeTile[]; open?: string }) {
  const view = useMemo(() => buildFlow(m, lib, Date.now()), [m, lib]);
  const icons = useMemo(() => appIcons(m.apps, tiles), [m, tiles]);
  const links = useMemo(() => appLinks(m.apps, tiles), [m, tiles]);
  const [card, setCard, closeCard] = useViewState<NodeId | null>("card", null);
  const [paused, setPaused] = useState(false);
  const [show, setShow] = useState<Show>("open");
  const [node, setNode] = useState<NodeId | undefined>();
  const top = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const details = useRef<HTMLDivElement>(null);

  const traced = open ? m.requests.find((r) => r.key === open) : undefined;
  const row = useCallback((key: string) => document.getElementById(`mr-${key}`), []);
  const select = (key: string | undefined) => (key ? navigate({ page: "media", id: key }) : closeTo({ page: "media" }));
  // A link to a request shows it, whatever the filter; one opened from elsewhere is scrolled to.
  const arrived = useRef(false);
  useEffect(() => {
    if (!traced) return;
    if (!node && !shown[show](traced)) setShow(inFlight(traced) ? "open" : shown.done(traced) ? "done" : "all");
    if (!arrived.current) window.setTimeout(() => scrollTo(row(traced.key), "center"), 50);
    arrived.current = true;
  }, [traced?.key]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    arrived.current = true;
  }, []);

  const toList = (s: Show, n?: NodeId) => {
    setShow(s);
    setNode(n);
    window.setTimeout(() => scrollTo(list.current), 0);
  };
  const toCard = (id: NodeId) => {
    setCard(id);
    window.setTimeout(() => scrollTo(details.current, "nearest"), 0);
  };
  const pickTile = (t: Tile) => (t.node ? toCard(t.node) : t.show && toList(t.show));
  const pickNode = (id: NodeId) => {
    const n = view.nodes[id];
    if (id === "dl" && n.badge) toList("open", "dl"); // what waits there
    else if (!KIND[id]) navigate({ page: "media", id: "library" }); // a folder: the storage view
    else if (card === id) closeCard();
    else toCard(id);
  };
  const shownApps = card ? view.nodes[card].apps : [];
  const here = card ? m.requests.filter((r) => inFlight(r) && at(r, view.layout.on) === card) : [];
  // Where they are asked for, each app has its own.
  const mine = (name: string) => (card !== "seerr" ? here : here.filter((r) => r.app === name)).length;
  return (
    <>
      <MediaTiles tiles={view.tiles} show={node ? "" : show} onPick={pickTile} />
      <div ref={top} className="mf-anchor">
        <FlowBoard
          view={view}
          requests={m.requests}
          traced={traced}
          paused={paused}
          icons={icons}
          open={card}
          onPause={() => setPaused((x) => !x)}
          onPick={pickNode}
          onTrace={(r) => select(r?.key)}
          onDetails={() => traced && scrollTo(row(traced.key), "center")}
          onClear={() => select(undefined)}
        />
      </div>
      <div ref={details}>
        {shownApps.map((a, i) => (
          <AppPanel
            key={a.name}
            a={a}
            apps={m.apps}
            edges={m.edges}
            icon={icons[a.name]}
            link={links[a.name]?.() ?? a.url}
            here={appsAt(card!, m.apps).includes(a) ? mine(a.name) : 0}
            onShow={() => toList("open", card!)}
            onClose={i === 0 ? closeCard : undefined}
          />
        ))}
      </div>
      <div ref={list} className="mf-anchor">
        <MediaRequests
          reqs={m.requests}
          apps={m.apps}
          on={view.layout.on}
          links={links}
          show={show}
          node={node}
          open={open}
          onShow={setShow}
          onNode={setNode}
          onOpen={select}
          onDiagram={() => scrollTo(top.current)}
        />
      </div>
    </>
  );
}

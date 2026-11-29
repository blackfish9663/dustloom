import { useEffect, useRef, useState } from "react";
import { api, type EntityDetails, type EntityRef, type Meta, type PathResult, type Problems, type Source, idOf } from "../api";
import { colorOfEdge, colorOfKind, colorOfSystem, edgeColor, edgeVerb, kindColor, kindLabel, kindShape, danglingColor } from "../theme";
import type { Direction, View } from "../view";

const short = (path: string, root?: string) => (root && path.startsWith(root + "/") ? "…/" + path.slice(root.length + 1) : path);

export function KindDot({ kind, dangling }: { kind: string; dangling?: boolean }) {
  return <span className="inline-block w-2 h-2 rounded-full shrink-0" style={{ background: colorOfKind(kind, dangling) }} />;
}

export function EdgeBadge({ type }: { type: string }) {
  const color = colorOfEdge(type);
  return (
    <span className="font-mono text-[10px] px-1 rounded border" style={{ color, borderColor: color + "66", background: color + "14" }}>
      {type}
    </span>
  );
}

export function Header({ meta, onRefresh }: { meta: Meta | null; onRefresh: () => void }) {
  return (
    <header className="h-12 shrink-0 flex items-center gap-4 px-4 border-b border-line bg-panel/80">
      <div className="flex items-center gap-2">
        <span className="w-2 h-2 rounded-full bg-accent shadow-[0_0_8px_#1da27e]" />
        <span className="font-semibold text-sm">Dustloom</span>
        {meta && <span className="font-mono text-[11px] text-faint">{meta.version}</span>}
      </div>
      {meta && (
        <>
          <span className="font-mono text-xs text-muted truncate" title={meta.root}>
            {meta.root}
          </span>
          <div className="ml-auto flex items-center gap-4 text-xs text-muted">
            <span>
              <b className="text-ink font-medium">{meta.entities}</b> entities
              {meta.dangling > 0 && <span className="text-faint"> ({meta.dangling} dangling)</span>}
            </span>
            <span>
              <b className="text-ink font-medium">{meta.edges}</b> edges
            </span>
            {meta.index.stale ? (
              <span className="chip !border-warn/50 text-warn" title={(meta.index.changed ?? []).join("\n")}>
                index out of date: run <code className="font-mono">{meta.index.hint}</code>
              </span>
            ) : (
              <span className="chip text-accent">index current</span>
            )}
            <button className="btn" onClick={onRefresh} title="Reload the index and validate the files again">
              Refresh
            </button>
          </div>
        </>
      )}
    </header>
  );
}

function Search({ onPick }: { onPick: (e: EntityRef) => void }) {
  const [text, setText] = useState("");
  const [results, setResults] = useState<EntityRef[]>([]);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!text.trim()) return setResults([]);
    const timer = setTimeout(() => api.search(text).then(setResults).catch(() => setResults([])), 120);
    return () => clearTimeout(timer);
  }, [text]);
  const pick = (e: EntityRef) => {
    onPick(e);
    setText("");
    setOpen(false);
  };
  return (
    <div className="relative">
      <input
        className="field"
        placeholder="Search services, topics, tables, owners…"
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 150)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && results[0]) pick(results[0]);
          if (e.key === "Escape") setOpen(false);
        }}
      />
      {open && results.length > 0 && (
        <ul className="absolute z-30 mt-1 w-full panel py-1 max-h-72 overflow-auto shadow-xl">
          {results.map((r) => (
            <li key={r.key}>
              <button className="w-full text-left px-2 py-1.5 hover:bg-panel2 flex items-center gap-2 text-sm" onMouseDown={() => pick(r)}>
                <KindDot kind={r.kind} dangling={r.dangling} />
                <span className="truncate">{r.name || r.id}</span>
                <span className="ml-auto font-mono text-[11px] text-faint">{r.id}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function Select({ label, value, options, onChange }: { label: string; value: string; options: string[]; onChange: (v: string) => void }) {
  return (
    <label className="block">
      <span className="text-[11px] text-muted">{label}</span>
      <select className="field mt-0.5" value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">All</option>
        {options.map((o) => (
          <option key={o} value={o}>
            {kindLabel[o] ?? o}
          </option>
        ))}
      </select>
    </label>
  );
}

interface SidebarProps {
  meta: Meta;
  view: View;
  update: (change: Partial<View>) => void;
  shown: number;
  total: number;
  truncated: boolean;
  path: PathResult | null;
  problems: Problems | null;
  onPick: (e: EntityRef) => void;
}

export function Sidebar({ meta, view, update, shown, total, truncated, path, problems, onPick }: SidebarProps) {
  const f = meta.facets;
  const filtered = view.env || view.kind || view.system || view.cluster || view.namespace;
  const directions: [Direction, string][] = [
    ["both", "Both"],
    ["down", "Dependencies"],
    ["up", "Dependents"],
  ];
  return (
    <aside className="w-72 shrink-0 border-r border-line bg-panel/60 overflow-y-auto p-3 space-y-5 text-sm">
      <section>
        <Search onPick={onPick} />
      </section>

      <section>
        <div className="section-title">View</div>
        {view.focus ? (
          <div className="space-y-2">
            <div className="flex items-center gap-2">
              <span className="text-muted">Around</span>
              <button className="font-mono text-accent hover:underline truncate" onClick={() => update({ node: view.focus })}>
                {view.focus}
              </button>
              <button className="btn ml-auto" onClick={() => update({ focus: "" })}>
                Show all
              </button>
            </div>
            <div className="flex gap-1">
              {directions.map(([dir, label]) => (
                <button key={dir} className={`btn flex-1 ${view.dir === dir ? "btn-on" : ""}`} onClick={() => update({ dir })}>
                  {label}
                </button>
              ))}
            </div>
            <label className="flex items-center gap-2">
              <span className="text-[11px] text-muted w-12">Depth {view.depth}</span>
              <input type="range" min={1} max={6} value={view.depth} onChange={(e) => update({ depth: Number(e.target.value) })} className="flex-1 accent-[#1da27e]" />
            </label>
          </div>
        ) : (
          <p className="text-muted text-xs">All entities. Double-click one to explore its neighborhood.</p>
        )}
        <div className="flex items-center gap-1 mt-2">
          <span className="text-[11px] text-muted mr-1">Color by</span>
          {(["kind", "system"] as const).map((c) => (
            <button key={c} className={`btn ${view.color === c ? "btn-on" : ""}`} onClick={() => update({ color: c })}>
              {c === "kind" ? "Kind" : "System"}
            </button>
          ))}
        </div>
        <p className="text-[11px] text-faint mt-2">
          Showing {shown} of {total}
          {truncated && <span className="text-warn"> (the most connected; explore one to see the rest)</span>}
        </p>
      </section>

      <section>
        <div className="section-title flex items-center">
          Filters
          {filtered && (
            <button className="ml-auto normal-case tracking-normal text-accent hover:underline" onClick={() => update({ env: "", kind: "", system: "", cluster: "", namespace: "" })}>
              clear
            </button>
          )}
        </div>
        <div className="grid grid-cols-2 gap-2">
          <Select label="Environment" value={view.env} options={f.envs} onChange={(env) => update({ env })} />
          <Select label="Kind" value={view.kind} options={f.kinds} onChange={(kind) => update({ kind })} />
          <Select label="System" value={view.system} options={f.systems} onChange={(system) => update({ system })} />
          <Select label="Cluster" value={view.cluster} options={f.clusters} onChange={(cluster) => update({ cluster })} />
          <div className="col-span-2">
            <Select label="Namespace" value={view.namespace} options={f.namespaces} onChange={(namespace) => update({ namespace })} />
          </div>
        </div>
      </section>

      <section>
        <div className="section-title">Path</div>
        {view.from || view.to ? (
          <div className="space-y-1.5">
            <div className="flex items-center gap-2 font-mono text-xs">
              <span className="text-muted w-8">from</span> {view.from || <span className="text-faint">pick an entity</span>}
            </div>
            <div className="flex items-center gap-2 font-mono text-xs">
              <span className="text-muted w-8">to</span> {view.to || <span className="text-faint">pick an entity</span>}
            </div>
            {path && (
              <p className="text-xs">
                {path.direction === "none" && <span className="text-warn">Not connected (within 10 hops).</span>}
                {path.direction === "forward" && (
                  <span className="text-ink/90">
                    {view.from} depends on {view.to}: {path.paths.length} path{path.paths.length > 1 ? "s" : ""}, shortest {path.paths[0].length} hop{path.paths[0].length > 1 ? "s" : ""}.
                  </span>
                )}
                {path.direction === "reverse" && (
                  <span className="text-ink/90">
                    {view.to} depends on {view.from}: {path.paths.length} path{path.paths.length > 1 ? "s" : ""}, shortest {path.paths[0].length} hop{path.paths[0].length > 1 ? "s" : ""}.
                  </span>
                )}
              </p>
            )}
            <button className="btn" onClick={() => update({ from: "", to: "" })}>
              Clear path
            </button>
          </div>
        ) : (
          <p className="text-muted text-xs">Select an entity, then use “Path from” and “Path to” to see how two entities connect.</p>
        )}
      </section>

      {problems && (
        <section>
          <div className="section-title">Validation</div>
          {problems.ok && problems.warnings === 0 ? (
            <p className="text-xs text-accent">The .loom files are valid.</p>
          ) : (
            <p className="text-xs">
              <span className={problems.errors ? "text-danger" : "text-accent"}>{problems.errors} errors</span>
              <span className="text-muted">, </span>
              <span className={problems.warnings ? "text-warn" : "text-muted"}>{problems.warnings} warnings</span>
            </p>
          )}
          {problems.index_differs && <p className="text-[11px] text-warn mt-1">The files differ from the index: run dustloom index.</p>}
          <ul className="mt-2 space-y-1.5 max-h-56 overflow-auto">
            {problems.problems.slice(0, 50).map((p, i) => (
              <li key={i} className="text-[11px] leading-snug">
                <button className="text-left hover:text-ink text-ink/80" onClick={() => p.entity && update({ node: p.entity })} disabled={!p.entity}>
                  <span className={p.severity === "error" ? "text-danger" : "text-warn"}>{p.code}</span> {p.message.split(meta.root).join("…")}
                  {p.file && (
                    <span className="block font-mono text-faint truncate">
                      {short(p.file, meta.root)}
                      {p.line ? `:${p.line}` : ""}
                    </span>
                  )}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section>
        <div className="section-title">Legend</div>
        {view.color === "system" && (
          <ul className="space-y-1 text-xs mb-3">
            {f.systems.map((system) => (
              <li key={system} className="flex items-center gap-2">
                <span className="inline-block w-2 h-2 rounded-full" style={{ background: colorOfSystem(system, f.systems) }} /> {system}
              </li>
            ))}
            <li className="flex items-center gap-2 text-faint">
              <span className="inline-block w-2 h-2 rounded-full" style={{ background: colorOfSystem(undefined, f.systems) }} /> no system
            </li>
          </ul>
        )}
        <ul className="space-y-1 text-xs">
          {Object.keys(kindColor).map((kind) => (
            <li key={kind} className="flex items-center gap-2">
              <KindDot kind={kind} /> {kindLabel[kind]}
              <span className="text-faint ml-auto">{kindShape[kind]}</span>
            </li>
          ))}
          <li className="flex items-center gap-2">
            <span className="inline-block w-2 h-2 rounded-full" style={{ background: danglingColor }} /> Dangling (not declared)
          </li>
          <li className="flex items-center gap-2">
            <span className="inline-block w-2 h-2 rounded-full ring-2 ring-danger/60" /> Has validation problems
          </li>
        </ul>
        <ul className="space-y-1 text-xs mt-3">
          {Object.entries(edgeColor).map(([type, color]) => (
            <li key={type} className="flex items-center gap-2">
              <span className="inline-block w-6 h-[2px]" style={{ background: `linear-gradient(90deg, ${color}44, ${color})` }} />
              <EdgeBadge type={type} />
              <span className="text-faint">{edgeVerb[type]}</span>
            </li>
          ))}
        </ul>
        <p className="text-[11px] text-faint mt-2">Edges brighten towards the target and end in an arrow: they point from the entity that starts the connection.</p>
      </section>
    </aside>
  );
}

function SourceView({ source, root }: { source: Source; root: string }) {
  const [lines, setLines] = useState<string[] | null>(null);
  const [error, setError] = useState("");
  const highlighted = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setLines(null);
    api.source(source.file).then((r) => setLines(r.lines), (e) => setError(String(e.message)));
  }, [source.file]);
  useEffect(() => highlighted.current?.scrollIntoView({ block: "center" }), [lines, source.line]);
  if (error) return <p className="text-danger text-xs">{error}</p>;
  if (!lines) return <p className="text-muted text-xs">Loading…</p>;
  return (
    <div className="mt-2 rounded-md border border-line bg-canvas max-h-80 overflow-auto font-mono text-[11px] leading-5">
      <div className="px-2 py-1 border-b border-line text-faint sticky top-0 bg-canvas">{short(source.file, root)}</div>
      {lines.map((line, i) => (
        <div key={i} ref={i + 1 === source.line ? highlighted : undefined} className={`flex ${i + 1 === source.line ? "bg-accent/15" : ""}`}>
          <span className="w-9 shrink-0 text-right pr-2 text-faint select-none">{i + 1}</span>
          <span className="whitespace-pre text-ink/90">{line}</span>
        </div>
      ))}
    </div>
  );
}

function Location({ source, root }: { source: Source; root: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div>
      <div className="flex items-center gap-2 text-xs">
        <button className="font-mono text-accent hover:underline truncate text-left" onClick={() => setOpen(!open)} title={source.file}>
          {short(source.file, root)}
          {source.line ? `:${source.line}` : ""}
        </button>
        <a className="btn !py-0.5 ml-auto shrink-0" href={`vscode://file${source.file}${source.line ? `:${source.line}` : ""}`}>
          Open in editor
        </a>
      </div>
      {open && <SourceView source={source} root={root} />}
    </div>
  );
}

function Link({ edge, other, onPick, root }: { edge: EntityDetails["dependencies"][number]["edge"]; other: EntityRef; onPick: (id: string) => void; root: string }) {
  const l = edge.link;
  const keys = (routing?: string[]) => (routing?.length ? ` (${routing.join(", ")})` : "");
  const topics = l.consume?.filter((c): c is string => typeof c === "string") ?? [];
  const queues = l.consume?.filter((c) => typeof c !== "string") ?? [];
  const details = [
    l.endpoints?.join(", "),
    l.access && `access: ${l.access}`,
    l.db !== undefined && `db ${l.db}`,
    l.keys?.length && `keys: ${l.keys.join(", ")}`,
    l.database && `database ${l.database}`,
    l.tables?.length && `tables: ${l.tables.join(", ")}`,
    l.collections?.length && `collections: ${l.collections.join(", ")}`,
    l.vhost && `vhost ${l.vhost}`,
    l.produce?.length && `produces ${l.produce.join(", ")}`,
    ...(l.publish ?? []).map((p) => (p.exchange ? `exchange ${p.exchange}${keys(p.routing_keys)}` : `queue ${p.queue}`)),
    topics.length > 0 && `consumes ${topics.join(", ")}`,
    ...queues.map((q) => `queue ${q.queue}${q.exchange ? ` ← ${q.exchange}${keys(q.routing_keys)}` : ""}`),
    l.group && `group ${l.group}`,
    l.via && `via ${l.via}`,
    l.env?.length && `only in ${l.env.join(", ")}`,
  ].filter(Boolean);
  return (
    <li className="py-1.5 border-b border-line/60 last:border-0">
      <div className="flex items-center gap-2">
        <EdgeBadge type={edge.type} />
        <KindDot kind={other.kind} dangling={other.dangling} />
        <button className="truncate hover:text-accent" onClick={() => onPick(other.id)}>
          {other.name || other.id}
        </button>
        {other.dangling && <span className="text-[10px] text-faint">dangling</span>}
        {edge.source && (
          <a className="ml-auto font-mono text-[10px] text-faint hover:text-accent shrink-0" href={`vscode://file${edge.source.file}:${edge.source.line ?? 1}`} title={`Declared at ${short(edge.source.file, root)}:${edge.source.line}`}>
            :{edge.source.line}
          </a>
        )}
      </div>
      {details.length > 0 && <div className="text-[11px] text-muted font-mono mt-0.5 break-words">{details.join(" · ")}</div>}
      {l.note && <div className="text-[11px] text-faint mt-0.5">{l.note}</div>}
    </li>
  );
}

interface DetailsProps {
  details: EntityDetails;
  meta: Meta;
  view: View;
  update: (change: Partial<View>) => void;
  problems: Problems | null;
  onClose: () => void;
}

export function Details({ details, meta, view, update, problems, onClose }: DetailsProps) {
  const e = details.entity;
  const own = problems?.problems.filter((p) => p.entity === e.id) ?? [];
  const pick = (id: string) => update({ node: id });
  const fields: [string, string | undefined][] = [
    ["System", e.system],
    ["Owner", e.owner],
    ["Language", e.language],
    ["URL", e.url],
    ["Framework", e.framework],
    ["Mode", e.mode],
  ];
  return (
    <aside className="w-96 shrink-0 border-l border-line bg-panel/80 overflow-y-auto p-4 space-y-5 text-sm">
      <div>
        <div className="flex items-start gap-2">
          <KindDot kind={e.kind} dangling={e.dangling} />
          <div className="min-w-0">
            <div className="text-[11px] uppercase tracking-wider" style={{ color: colorOfKind(e.kind, e.dangling) }}>
              {kindLabel[e.kind] ?? e.kind}
              {e.dangling && " · dangling"}
            </div>
            <h2 className="text-base font-semibold leading-tight">{e.name || e.id}</h2>
            <div className="font-mono text-xs text-muted">{details.key}</div>
          </div>
          <button className="ml-auto text-muted hover:text-ink text-lg leading-none" onClick={onClose} aria-label="Close">
            ×
          </button>
        </div>
        {e.description && <p className="text-ink/80 mt-2 text-sm">{e.description}</p>}
        {e.dangling && <p className="text-xs text-warn mt-2">No .loom file declares this entity; only links point to it. Declare it, or fix the links.</p>}
      </div>

      <div className="flex flex-wrap gap-1.5">
        <button className="btn" onClick={() => update({ focus: e.id, dir: "both", node: e.id })}>
          Explore neighborhood
        </button>
        <button className="btn" onClick={() => update({ focus: e.id, dir: "up", depth: 6, node: e.id })} title="Everything that depends on it">
          Blast radius ({details.affected})
        </button>
        <button className="btn" onClick={() => update({ focus: e.id, dir: "down", depth: 6, node: e.id })}>
          Dependencies
        </button>
        <button className={`btn ${view.from === e.id ? "btn-on" : ""}`} onClick={() => update({ from: e.id })}>
          Path from
        </button>
        <button className={`btn ${view.to === e.id ? "btn-on" : ""}`} onClick={() => update({ to: e.id })}>
          Path to
        </button>
      </div>

      {own.length > 0 && (
        <section>
          <div className="section-title">Problems</div>
          <ul className="space-y-1">
            {own.map((p, i) => (
              <li key={i} className="text-xs">
                <span className={p.severity === "error" ? "text-danger" : "text-warn"}>{p.code}</span> {p.message}
              </li>
            ))}
          </ul>
        </section>
      )}

      <section>
        <dl className="grid grid-cols-[88px_1fr] gap-y-1 text-xs">
          {fields
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-muted">{k}</dt>
                <dd className="break-words">{v}</dd>
              </div>
            ))}
          {e.tags && e.tags.length > 0 && (
            <div className="contents">
              <dt className="text-muted">Tags</dt>
              <dd className="flex flex-wrap gap-1">
                {e.tags.map((t) => (
                  <span key={t} className="chip">
                    {t}
                  </span>
                ))}
              </dd>
            </div>
          )}
        </dl>
        {e.deploy && e.deploy.length > 0 && (
          <table className="w-full mt-3 text-xs">
            <thead>
              <tr className="text-muted text-left">
                <th className="font-normal">Cluster</th>
                <th className="font-normal">Namespace</th>
                <th className="font-normal">Env</th>
              </tr>
            </thead>
            <tbody className="font-mono">
              {e.deploy.map((d, i) => (
                <tr key={i}>
                  <td>{d.cluster}</td>
                  <td>{d.namespace ?? "—"}</td>
                  <td>{d.env ?? "all"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {details.source && (
        <section>
          <div className="section-title">Declared in</div>
          <Location source={details.source} root={meta.root} />
        </section>
      )}

      <section>
        <div className="section-title">Calls and uses ({details.dependencies.length})</div>
        {details.dependencies.length === 0 ? (
          <p className="text-xs text-faint">Nothing.</p>
        ) : (
          <ul>
            {details.dependencies.map((d) => (
              <Link key={d.edge.type + d.entity.key} edge={d.edge} other={d.entity} onPick={pick} root={meta.root} />
            ))}
          </ul>
        )}
      </section>

      <section>
        <div className="section-title">Used by ({details.dependents.length})</div>
        {details.dependents.length === 0 ? (
          <p className="text-xs text-faint">Nothing declares a link to it.</p>
        ) : (
          <ul>
            {details.dependents.map((d) => (
              <Link key={d.edge.type + d.entity.key} edge={d.edge} other={d.entity} onPick={pick} root={meta.root} />
            ))}
          </ul>
        )}
      </section>
    </aside>
  );
}

export { idOf };

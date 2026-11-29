import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type EntityDetails, type EntityRef, type Graph, type Meta, type PathResult, type Problems } from "./api";
import { edgeKey, GraphScene, type Highlight } from "./components/GraphScene";
import { Details, Header, Sidebar } from "./components/Panels";
import { useView } from "./view";

function Message({ title, children }: { title: string; children?: React.ReactNode }) {
  return (
    <div className="absolute inset-0 flex items-center justify-center">
      <div className="panel p-6 max-w-lg text-center">
        <h2 className="font-semibold mb-2">{title}</h2>
        <div className="text-sm text-muted">{children}</div>
      </div>
    </div>
  );
}

export default function App() {
  const [view, update] = useView();
  const [refresh, setRefresh] = useState(0);
  const [meta, setMeta] = useState<Meta | null>(null);
  const [metaError, setMetaError] = useState("");
  const [graph, setGraph] = useState<Graph | null>(null);
  const [graphError, setGraphError] = useState("");
  const [details, setDetails] = useState<EntityDetails | null>(null);
  const [path, setPath] = useState<PathResult | null>(null);
  const [problems, setProblems] = useState<Problems | null>(null);

  useEffect(() => {
    api.meta().then(
      (m) => {
        setMeta(m);
        setMetaError("");
      },
      (e) => setMetaError(e.message),
    );
    api.problems().then(setProblems, () => setProblems(null));
  }, [refresh]);

  const { env, kind, system, cluster, namespace, focus, depth, dir } = view;
  useEffect(() => {
    if (!meta) return;
    let current = true;
    api.graph({ env, kind, system, cluster, namespace, focus, depth: focus ? depth : undefined, dir: focus ? dir : undefined }).then(
      (g) => {
        if (!current) return;
        setGraph(g);
        setGraphError("");
      },
      (e) => current && setGraphError(e.message),
    );
    return () => {
      current = false;
    };
  }, [meta, env, kind, system, cluster, namespace, focus, depth, dir]);

  useEffect(() => {
    if (!view.node || !meta) return setDetails(null);
    let current = true;
    api.entity(view.node, env || undefined).then(
      (d) => current && setDetails(d),
      () => current && setDetails(null),
    );
    return () => {
      current = false;
    };
  }, [view.node, env, meta]);

  useEffect(() => {
    if (!view.from || !view.to || view.from === view.to || !meta) return setPath(null);
    let current = true;
    api.path(view.from, view.to, env || undefined).then(
      (p) => current && setPath(p),
      () => current && setPath(null),
    );
    return () => {
      current = false;
    };
  }, [view.from, view.to, env, meta]);

  const keyOfId = useMemo(() => new Map((graph?.nodes ?? []).map((n) => [n.id, n.key])), [graph]);
  const selected = view.node ? keyOfId.get(view.node) ?? null : null;
  const focusKey = view.focus ? keyOfId.get(view.focus) ?? null : null;

  const highlight = useMemo<Highlight | null>(() => {
    if (!graph) return null;
    if (path && path.paths.length) {
      const nodes = new Set<string>(), edges = new Set<string>();
      for (const p of path.paths)
        for (const e of p) {
          nodes.add(e.from).add(e.to);
          edges.add(edgeKey(e));
        }
      return { nodes, edges, path: true };
    }
    if (selected) {
      const nodes = new Set<string>([selected]), edges = new Set<string>();
      for (const e of graph.edges)
        if (e.from === selected || e.to === selected) {
          nodes.add(e.from).add(e.to);
          edges.add(edgeKey(e));
        }
      return { nodes, edges, path: false };
    }
    return null;
  }, [graph, path, selected]);

  const problemKeys = useMemo(() => {
    const map = new Map<string, "error" | "warning">();
    for (const p of problems?.problems ?? []) {
      const key = p.entity && keyOfId.get(p.entity);
      if (key && map.get(key) !== "error") map.set(key, p.severity);
    }
    return map;
  }, [problems, keyOfId]);

  const onPick = useCallback(
    (e: EntityRef) => update(keyOfId.has(e.id) ? { node: e.id } : { node: e.id, focus: e.id }),
    [keyOfId, update],
  );
  const idOfKey = (key: string) => key.slice(key.indexOf(":") + 1);

  return (
    <div className="h-full flex flex-col">
      <Header meta={meta} onRefresh={() => setRefresh((r) => r + 1)} />
      <div className="flex-1 flex min-h-0">
        {meta && (
          <Sidebar
            meta={meta}
            view={view}
            update={update}
            shown={graph?.nodes.length ?? 0}
            total={graph?.total ?? 0}
            truncated={graph?.truncated ?? false}
            path={path}
            problems={problems}
            onPick={onPick}
          />
        )}
        <main className="flex-1 relative min-w-0 bg-canvas">
          {metaError && (
            <Message title="No graph to show">
              <p>{metaError}</p>
              <p className="mt-2">Then click Refresh, or reload the page.</p>
            </Message>
          )}
          {!metaError && graph && graph.nodes.length > 0 && (
            <GraphScene
              graph={graph}
              selected={selected}
              focus={focusKey}
              highlight={highlight}
              problems={problemKeys}
              onSelect={(key) => update({ node: key ? idOfKey(key) : "" })}
              onExplore={(key) => update({ focus: idOfKey(key), node: idOfKey(key) })}
              colorBy={view.color}
              systems={meta?.facets.systems ?? []}
            />
          )}
          {!metaError && graph && graph.nodes.length === 0 && <Message title="Nothing to show">No entities match these filters.</Message>}
          {graphError && <Message title="Cannot show this view">{graphError}</Message>}
          <div className="absolute bottom-3 right-3 text-[11px] text-faint pointer-events-none select-none">
            Click: select · Double-click: explore · Drag: rotate · Right-drag: pan · Scroll: zoom
          </div>
        </main>
        {details && meta && (
          <Details details={details} meta={meta} view={view} update={update} problems={problems} onClose={() => update({ node: "" })} />
        )}
      </div>
    </div>
  );
}

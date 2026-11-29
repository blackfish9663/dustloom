// The view state lives in the URL, so every view can be shared or bookmarked.
import { useCallback, useEffect, useState } from "react";

export type Direction = "both" | "down" | "up";

export interface View {
  env: string;
  kind: string;
  system: string;
  cluster: string;
  namespace: string;
  focus: string; // explore the neighborhood of this entity id
  depth: number;
  dir: Direction;
  node: string; // selected entity id
  from: string; // path start
  to: string; // path end
  color: "kind" | "system"; // what node colors show
}

const defaults: View = {
  env: "", kind: "", system: "", cluster: "", namespace: "",
  focus: "", depth: 2, dir: "both", node: "", from: "", to: "", color: "kind",
};

function read(): View {
  const q = new URLSearchParams(window.location.search);
  const text = (name: keyof View) => q.get(name) ?? "";
  const depth = Number(q.get("depth"));
  const dir = q.get("dir");
  return {
    env: text("env"), kind: text("kind"), system: text("system"), cluster: text("cluster"), namespace: text("namespace"),
    focus: text("focus"), node: text("node"), from: text("from"), to: text("to"),
    depth: depth >= 1 && depth <= 6 ? depth : defaults.depth,
    dir: dir === "down" || dir === "up" ? dir : "both",
    color: q.get("color") === "system" ? "system" : "kind",
  };
}

function write(view: View): string {
  const q = new URLSearchParams();
  for (const name of Object.keys(defaults) as (keyof View)[]) {
    if (view[name] !== defaults[name]) q.set(name, String(view[name]));
  }
  const search = q.toString();
  return `${window.location.pathname}${search ? `?${search}` : ""}`;
}

/** useView returns the view from the URL and a function to change it. */
export function useView(): [View, (change: Partial<View>, replace?: boolean) => void] {
  const [view, setView] = useState(read);
  useEffect(() => {
    const onPop = () => setView(read());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const update = useCallback((change: Partial<View>, replace = false) => {
    setView((current) => {
      const next = { ...current, ...change };
      const url = write(next);
      if (url !== `${window.location.pathname}${window.location.search}`) {
        window.history[replace ? "replaceState" : "pushState"](null, "", url);
      }
      return next;
    });
  }, []);
  return [view, update];
}

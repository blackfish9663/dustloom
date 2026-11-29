// Types and calls for the read-only JSON API served by `dustloom ui`.

export type Vec3 = [number, number, number];

export interface IndexState {
  path: string;
  stale: boolean;
  changed?: string[];
  hint?: string;
}

export interface Meta {
  root: string;
  version: string;
  index: IndexState;
  entities: number;
  dangling: number;
  edges: number;
  facets: { kinds: string[]; systems: string[]; envs: string[]; clusters: string[]; namespaces: string[] };
}

export interface GraphNode {
  key: string;
  kind: string;
  id: string;
  name?: string;
  system?: string;
  dangling?: boolean;
  degree: number;
  distance?: number;
  position: Vec3;
}

export interface GraphEdge {
  from: string;
  type: "HTTP" | "READS" | "WRITES" | "PUBLISHES" | "CONSUMES" | "DATA_FROM" | string;
  to: string;
}

export interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
  total: number;
  truncated: boolean;
  index: IndexState;
}

export interface Source {
  file: string;
  line?: number;
}

export interface Publish {
  exchange?: string;
  queue?: string;
  routing_keys?: string[];
}

/** A Kafka topic name, or a RabbitMQ queue entry. */
export type Consume = string | { queue?: string; exchange?: string; routing_keys?: string[] };

export interface LinkProperties {
  endpoints?: string[];
  via?: string;
  access?: string;
  db?: number;
  keys?: string[];
  database?: string;
  tables?: string[];
  collections?: string[];
  vhost?: string;
  produce?: string[];
  publish?: Publish[];
  consume?: Consume[];
  group?: string;
  env?: string[];
  note?: string;
}

export interface EntityRef {
  key: string;
  kind: string;
  id: string;
  name?: string;
  dangling?: boolean;
  source?: Source;
}

export interface EdgeRef {
  from: string;
  type: string;
  to: string;
  link: LinkProperties;
  source?: Source;
}

export interface Deploy {
  cluster: string;
  namespace?: string;
  env?: string;
}

export interface Entity {
  kind: string;
  id: string;
  name?: string;
  description?: string;
  system?: string;
  owner?: string;
  tags?: string[];
  language?: string;
  url?: string;
  framework?: string;
  mode?: string;
  deploy?: Deploy[];
  dangling?: boolean;
}

export interface EntityDetails {
  key: string;
  entity: Entity;
  source?: Source;
  dependencies: { entity: EntityRef; edge: EdgeRef }[];
  dependents: { entity: EntityRef; edge: EdgeRef }[];
  affected: number;
}

export interface PathResult {
  direction: "forward" | "reverse" | "none";
  paths: EdgeRef[][];
}

export interface Problem {
  severity: "error" | "warning";
  code: string;
  file?: string;
  line?: number;
  entity?: string;
  message: string;
}

export interface Problems {
  ok: boolean;
  errors: number;
  warnings: number;
  problems: Problem[];
  index_differs: boolean;
}

export class ApiError extends Error {}

async function get<T>(path: string, params: Record<string, string | number | undefined> = {}): Promise<T> {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") query.set(name, String(value));
  }
  const response = await fetch(`/api/${path}${query.size ? `?${query}` : ""}`);
  const body = await response.json().catch(() => ({ error: response.statusText }));
  if (!response.ok) throw new ApiError(body.error ?? response.statusText);
  return body as T;
}

export const api = {
  meta: () => get<Meta>("meta"),
  graph: (params: Record<string, string | number | undefined>) => get<Graph>("graph", params),
  entity: (id: string, env?: string) => get<EntityDetails>("entity", { id, env }),
  search: (q: string, limit = 12) => get<EntityRef[]>("search", { q, limit }),
  path: (from: string, to: string, env?: string) => get<PathResult>("path", { from, to, env }),
  problems: () => get<Problems>("problems"),
  source: (file: string) => get<{ file: string; lines: string[] }>("source", { file }),
};

/** The id part of a kind:id key. */
export const idOf = (key: string) => key.slice(key.indexOf(":") + 1);

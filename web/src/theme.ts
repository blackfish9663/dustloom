// Colors shared by the 3D scene and the panels.

export const kindColor: Record<string, string> = {
  app: "#22d3ee",
  "web-app": "#a855f7",
  redis: "#f97316",
  postgres: "#818cf8",
  mysql: "#facc15",
  mongodb: "#10b981",
  kafka: "#f472b6",
  rabbitmq: "#a3e635",
};

export const kindLabel: Record<string, string> = {
  app: "App",
  "web-app": "Web app",
  redis: "Redis",
  postgres: "Postgres",
  mysql: "MySQL",
  mongodb: "MongoDB",
  kafka: "Kafka",
  rabbitmq: "RabbitMQ",
};

/** Shapes group kinds: services are round, data stores are cylinders, and
 * message brokers are octahedra. */
export const kindShape: Record<string, string> = {
  app: "sphere",
  "web-app": "icosahedron",
  redis: "cylinder",
  postgres: "cylinder",
  mysql: "cylinder",
  mongodb: "cylinder",
  kafka: "octahedron",
  rabbitmq: "octahedron",
};

export const edgeColor: Record<string, string> = {
  HTTP: "#3b82f6",
  READS: "#22c55e",
  WRITES: "#eab308",
  PUBLISHES: "#ec4899",
  CONSUMES: "#a78bfa",
  DATA_FROM: "#2dd4bf",
};

export const edgeVerb: Record<string, string> = {
  HTTP: "calls",
  READS: "reads from",
  WRITES: "writes to",
  PUBLISHES: "publishes to",
  CONSUMES: "consumes from",
  DATA_FROM: "gets data from (derived)",
};

export const danglingColor = "#64748b";
export const problemColor = "#e05252";
export const pathColor = "#f0abfc";
export const background = "#06090f";

const systemPalette = ["#22d3ee", "#a855f7", "#22c55e", "#eab308", "#3b82f6", "#ec4899", "#f87171", "#34d399", "#a78bfa", "#fb923c", "#06b6d4", "#f0abfc"];

/** colorOfSystem gives each system a color by its place in the sorted list of
 * systems, so up to 12 systems get distinct colors. */
export function colorOfSystem(system: string | undefined, systems: string[]): string {
  const index = system ? systems.indexOf(system) : -1;
  return index < 0 ? "#94a3b8" : systemPalette[index % systemPalette.length];
}

export const colorOfKind = (kind: string, dangling?: boolean) => (dangling ? danglingColor : kindColor[kind] ?? "#94a3b8");
export const colorOfEdge = (type: string) => edgeColor[type] ?? "#94a3b8";

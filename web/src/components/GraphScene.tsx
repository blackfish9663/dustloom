import { Canvas, ThreeEvent, useFrame, useThree } from "@react-three/fiber";
import { Html, OrbitControls } from "@react-three/drei";
import { Bloom, EffectComposer } from "@react-three/postprocessing";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import * as THREE from "three";
import type { OrbitControls as OrbitControlsImpl } from "three-stdlib";
import type { Graph, GraphNode } from "../api";
import { background, colorOfEdge, colorOfKind, colorOfSystem, pathColor, problemColor, kindShape } from "../theme";

export interface Highlight {
  nodes: Set<string>; // node keys
  edges: Set<string>; // edge keys: from|type|to
  path: boolean; // highlight is a path: color it as one
}

export const edgeKey = (e: { from: string; type: string; to: string }) => `${e.from}|${e.type}|${e.to}`;

interface Props {
  graph: Graph;
  selected: string | null; // node key
  focus: string | null; // node key
  highlight: Highlight | null;
  problems: Map<string, "error" | "warning">; // by node key
  onSelect: (key: string | null) => void;
  onExplore: (key: string) => void;
  colorBy: "kind" | "system";
  systems: string[]; // every system, sorted: decides system colors
}

// Nodes shrink as the graph grows, so large graphs stay readable.
let sizeScale = 1;
const radiusOf = (n: GraphNode) => (4 + Math.min(6, Math.sqrt(n.degree) * 1.6)) * (n.dangling ? 0.75 : 1) * sizeScale;
const bg = new THREE.Color(background);

/** nodeColor returns a node's color for the current highlight. Values above 1
 * make it glow through the bloom pass. */
function nodeColor(n: GraphNode, props: Props): THREE.Color {
  const color = new THREE.Color(props.colorBy === "system" && !n.dangling ? colorOfSystem(n.system, props.systems) : colorOfKind(n.kind, n.dangling));
  if (props.selected === n.key) return color.multiplyScalar(2.2);
  if (props.highlight) {
    if (!props.highlight.nodes.has(n.key)) return color.lerp(bg, 0.82);
    return props.highlight.path ? color.lerp(new THREE.Color(pathColor), 0.35).multiplyScalar(1.6) : color.multiplyScalar(1.4);
  }
  return color.multiplyScalar(n.key === props.focus ? 1.9 : 1.35);
}

const geometries: Record<string, () => THREE.BufferGeometry> = {
  sphere: () => new THREE.SphereGeometry(1, 24, 16),
  icosahedron: () => new THREE.IcosahedronGeometry(1.15, 0),
  cylinder: () => new THREE.CylinderGeometry(0.9, 0.9, 1.5, 24),
  octahedron: () => new THREE.OctahedronGeometry(1.2, 0),
};
const shapeOf = (kind: string) => kindShape[kind] ?? "sphere";

function NodeSet({ shape, nodes, props, onHover }: { shape: string; nodes: GraphNode[]; props: Props; onHover: (key: string | null) => void }) {
  const mesh = useRef<THREE.InstancedMesh>(null!);
  const geometry = useMemo(() => geometries[shape](), [shape]);
  useLayoutEffect(() => {
    const dummy = new THREE.Object3D();
    nodes.forEach((n, i) => {
      const color = nodeColor(n, props);
      dummy.position.set(...n.position);
      dummy.scale.setScalar(radiusOf(n));
      dummy.updateMatrix();
      mesh.current.setMatrixAt(i, dummy.matrix);
      mesh.current.setColorAt(i, color);
    });
    mesh.current.instanceMatrix.needsUpdate = true;
    if (mesh.current.instanceColor) mesh.current.instanceColor.needsUpdate = true;
    (mesh.current.material as THREE.Material).needsUpdate = true;
    mesh.current.computeBoundingSphere();
  }, [nodes, props]);

  const at = (e: ThreeEvent<MouseEvent | PointerEvent>) => (e.instanceId === undefined ? null : nodes[e.instanceId]);
  return (
    <instancedMesh
      ref={mesh}
      args={[geometry, undefined, nodes.length]}
      onPointerOver={(e) => {
        e.stopPropagation();
        const n = at(e);
        if (n) onHover(n.key);
      }}
      onPointerOut={() => onHover(null)}
      onClick={(e) => {
        e.stopPropagation();
        const n = at(e);
        if (n) props.onSelect(n.key);
      }}
      onDoubleClick={(e) => {
        e.stopPropagation();
        const n = at(e);
        if (n) props.onExplore(n.key);
      }}
    >
      <meshBasicMaterial toneMapped={false} />
    </instancedMesh>
  );
}

const glowVertex = `
attribute float size;
attribute vec3 color;
uniform float scale;
varying vec3 vColor;
void main() {
  vColor = color;
  vec4 mv = modelViewMatrix * vec4(position, 1.0);
  gl_PointSize = size * scale / -mv.z;
  gl_Position = projectionMatrix * mv;
}`;

const glowFragment = `
uniform float opacity;
varying vec3 vColor;
void main() {
  float d = length(gl_PointCoord - 0.5) * 2.0;
  float a = pow(max(1.0 - d, 0.0), 2.2) * opacity;
  gl_FragColor = vec4(vColor * a, a);
}`;

/** Glow draws a soft, camera-facing halo behind every node that fades to
 * nothing at its edge, and adds it onto the scene, so nodes shine through the
 * bloom pass. Dimmed nodes get a dark halo: no glow. */
function Glow({ nodes, props }: { nodes: GraphNode[]; props: Props }) {
  const { size, viewport, camera } = useThree();
  const geometry = useMemo(() => {
    const positions: number[] = [], colors: number[] = [], sizes: number[] = [];
    for (const n of nodes) {
      const c = nodeColor(n, props);
      positions.push(...n.position);
      colors.push(c.r, c.g, c.b);
      sizes.push(radiusOf(n) * 5.5);
    }
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.Float32BufferAttribute(positions, 3));
    g.setAttribute("color", new THREE.Float32BufferAttribute(colors, 3));
    g.setAttribute("size", new THREE.Float32BufferAttribute(sizes, 1));
    return g;
  }, [nodes, props]);
  // World units to pixels at distance 1: viewport height over the view's height.
  const fov = ((camera as THREE.PerspectiveCamera).fov * Math.PI) / 180;
  const scale = (size.height * viewport.dpr) / (2 * Math.tan(fov / 2));
  const material = useMemo(
    () =>
      new THREE.ShaderMaterial({
        vertexShader: glowVertex,
        fragmentShader: glowFragment,
        uniforms: { scale: { value: 1 }, opacity: { value: 0.8 } },
        transparent: true,
        depthWrite: false,
        blending: THREE.AdditiveBlending,
        toneMapped: false,
      }),
    [],
  );
  material.uniforms.scale.value = scale;
  return <points geometry={geometry} material={material} raycast={() => null} />;
}

/** Halos mark nodes with validation problems. */
function Halos({ nodes, problems }: { nodes: GraphNode[]; problems: Map<string, "error" | "warning"> }) {
  const flagged = nodes.filter((n) => problems.has(n.key));
  const mesh = useRef<THREE.InstancedMesh>(null!);
  useLayoutEffect(() => {
    if (!flagged.length) return;
    const dummy = new THREE.Object3D();
    flagged.forEach((n, i) => {
      dummy.position.set(...n.position);
      dummy.scale.setScalar(radiusOf(n) * 1.6);
      dummy.updateMatrix();
      mesh.current.setMatrixAt(i, dummy.matrix);
      const color = new THREE.Color(problems.get(n.key) === "error" ? problemColor : "#eab308");
      mesh.current.setColorAt(i, color);
    });
    mesh.current.instanceMatrix.needsUpdate = true;
    if (mesh.current.instanceColor) mesh.current.instanceColor.needsUpdate = true;
    (mesh.current.material as THREE.Material).needsUpdate = true;
  }, [flagged, problems]);
  if (!flagged.length) return null;
  return (
    <instancedMesh key={flagged.length} ref={mesh} args={[undefined, undefined, flagged.length]} raycast={() => null}>
      <sphereGeometry args={[1, 20, 14]} />
      <meshBasicMaterial toneMapped={false} transparent opacity={0.09} depthWrite={false} wireframe />
    </instancedMesh>
  );
}

/** Edges are lines that brighten from the initiator to the target, with an
 * arrowhead at the target. */
function Edges({ props, byKey }: { props: Props; byKey: Map<string, GraphNode> }) {
  const { graph, highlight } = props;
  const lines = useMemo(() => {
    const positions: number[] = [];
    const colors: number[] = [];
    for (const e of graph.edges) {
      const from = byKey.get(e.from), to = byKey.get(e.to);
      if (!from || !to) continue;
      const lit = highlight?.edges.has(edgeKey(e));
      const base = new THREE.Color(lit && highlight?.path ? pathColor : colorOfEdge(e.type));
      let start = base.clone().multiplyScalar(0.3);
      let end = base.clone().multiplyScalar(lit ? 1.8 : 1);
      if (highlight && !lit) {
        start = start.lerp(bg, 0.85);
        end = end.lerp(bg, 0.85);
      }
      positions.push(...from.position, ...to.position);
      colors.push(start.r, start.g, start.b, end.r, end.g, end.b);
    }
    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute("position", new THREE.Float32BufferAttribute(positions, 3));
    geometry.setAttribute("color", new THREE.Float32BufferAttribute(colors, 3));
    return geometry;
  }, [graph, highlight, byKey]);

  const arrows = useRef<THREE.InstancedMesh>(null!);
  useLayoutEffect(() => {
    if (!graph.edges.length) return;
    const dummy = new THREE.Object3D();
    const up = new THREE.Vector3(0, 1, 0);
    graph.edges.forEach((e, i) => {
      const from = byKey.get(e.from), to = byKey.get(e.to);
      if (!from || !to) return;
      const a = new THREE.Vector3(...from.position), b = new THREE.Vector3(...to.position);
      const dir = b.clone().sub(a).normalize();
      dummy.position.copy(b.clone().sub(dir.clone().multiplyScalar(radiusOf(to) + 3)));
      dummy.quaternion.setFromUnitVectors(up, dir);
      dummy.scale.setScalar(1);
      dummy.updateMatrix();
      arrows.current.setMatrixAt(i, dummy.matrix);
      const lit = highlight?.edges.has(edgeKey(e));
      const color = new THREE.Color(lit && highlight?.path ? pathColor : colorOfEdge(e.type)).multiplyScalar(lit ? 1.8 : 1);
      arrows.current.setColorAt(i, highlight && !lit ? color.lerp(bg, 0.85) : color);
    });
    arrows.current.instanceMatrix.needsUpdate = true;
    if (arrows.current.instanceColor) arrows.current.instanceColor.needsUpdate = true;
    (arrows.current.material as THREE.Material).needsUpdate = true;
  }, [graph, highlight, byKey]);

  return (
    <>
      <lineSegments geometry={lines} raycast={() => null}>
        <lineBasicMaterial vertexColors transparent opacity={graph.nodes.length > 150 && !highlight ? 0.4 : 0.75} toneMapped={false} depthWrite={false} />
      </lineSegments>
      {graph.edges.length > 0 && (
        <instancedMesh key={graph.edges.length} ref={arrows} args={[undefined, undefined, graph.edges.length]} raycast={() => null}>
          <coneGeometry args={[1.5, 4.5, 10]} />
          <meshBasicMaterial toneMapped={false} />
        </instancedMesh>
      )}
    </>
  );
}

function Labels({ nodes, props, hovered }: { nodes: GraphNode[]; props: Props; hovered: string | null }) {
  const few = nodes.length <= 60;
  const shown = nodes.filter(
    (n) =>
      few ||
      n.key === hovered ||
      n.key === props.selected ||
      n.key === props.focus ||
      (props.highlight && props.highlight.nodes.size <= 40 && props.highlight.nodes.has(n.key)),
  );
  return (
    <>
      {shown.map((n) => {
        const dim = props.highlight && !props.highlight.nodes.has(n.key) && n.key !== props.selected;
        return (
          // The label's bottom edge sits on top of the node, so on a dense map it
          // cannot be mistaken for a neighbor's.
          <Html key={n.key} position={[n.position[0], n.position[1] + radiusOf(n) * 1.15, n.position[2]]} zIndexRange={[20, 0]} style={{ pointerEvents: "none" }}>
            <div className="label3d" style={{ opacity: dim ? 0.35 : 1, borderColor: n.key === props.selected ? "#1da27e" : undefined, transform: "translate(-50%, calc(-100% - 2px))" }}>
              {n.name || n.id}
              {n.dangling && <span className="text-muted"> · dangling</span>}
            </div>
          </Html>
        );
      })}
    </>
  );
}

/** Rig frames the graph when it changes and glides to the selected node. */
function Rig({ graph, target }: { graph: Graph; target: THREE.Vector3 | null }) {
  const { camera, controls } = useThree() as { camera: THREE.PerspectiveCamera; controls: OrbitControlsImpl | null };
  const goal = useRef<THREE.Vector3 | null>(null);
  useEffect(() => {
    let radius = 40;
    for (const n of graph.nodes) radius = Math.max(radius, Math.hypot(...n.position));
    const distance = radius * 2.3 + 90;
    const direction = camera.position.clone().sub(controls?.target ?? new THREE.Vector3());
    if (direction.lengthSq() === 0) direction.set(0, 0, 1);
    camera.position.copy(direction.normalize().multiplyScalar(distance));
    camera.far = distance * 6;
    camera.updateProjectionMatrix();
    controls?.target.set(0, 0, 0);
    goal.current = null;
  }, [graph, camera, controls]);
  useEffect(() => {
    goal.current = target;
  }, [target]);
  useFrame(() => {
    if (!controls || !goal.current) return;
    const delta = goal.current.clone().sub(controls.target).multiplyScalar(0.12);
    if (delta.lengthSq() < 0.0001) {
      goal.current = null;
      return;
    }
    controls.target.add(delta);
    camera.position.add(delta);
    controls.update();
  });
  return null;
}

export function GraphScene(props: Props) {
  const [hovered, setHovered] = useState<string | null>(null);
  sizeScale = Math.max(0.45, Math.min(1, 9 / Math.sqrt(props.graph.nodes.length)));
  const byKey = useMemo(() => new Map(props.graph.nodes.map((n) => [n.key, n])), [props.graph]);
  const shapes = useMemo(() => {
    const groups = new Map<string, GraphNode[]>();
    for (const n of props.graph.nodes) {
      const shape = shapeOf(n.kind);
      groups.set(shape, [...(groups.get(shape) ?? []), n]);
    }
    return [...groups.entries()];
  }, [props.graph]);
  const selectedNode = props.selected ? byKey.get(props.selected) : undefined;
  const target = useMemo(() => (selectedNode ? new THREE.Vector3(...selectedNode.position) : null), [selectedNode]);

  useEffect(() => {
    document.body.style.cursor = hovered ? "pointer" : "";
  }, [hovered]);

  return (
    <Canvas
      camera={{ fov: 50, near: 1, far: 5000, position: [0, 60, 800] }}
      dpr={[1, 2]}
      onPointerMissed={(e) => e.type === "click" && props.onSelect(null)}
      gl={{ antialias: true, powerPreference: "high-performance" }}
    >
      <color attach="background" args={[background]} />
      {shapes.map(([shape, nodes]) => (
        <NodeSet key={`${shape}-${nodes.length}`} shape={shape} nodes={nodes} props={props} onHover={setHovered} />
      ))}
      <Glow nodes={props.graph.nodes} props={props} />
      <Halos nodes={props.graph.nodes} problems={props.problems} />
      <Edges props={props} byKey={byKey} />
      <Labels nodes={props.graph.nodes} props={props} hovered={hovered} />
      <OrbitControls makeDefault enableDamping dampingFactor={0.08} rotateSpeed={0.6} zoomSpeed={0.8} />
      <Rig graph={props.graph} target={target} />
      <EffectComposer>
        <Bloom mipmapBlur luminanceThreshold={0.25} luminanceSmoothing={0.7} intensity={0.9} radius={0.75} />
      </EffectComposer>
    </Canvas>
  );
}

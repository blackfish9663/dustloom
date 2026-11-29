// Package ui serves the graph explorer: a static web bundle and a read-only
// JSON API over the indexed graph of one root.
package ui

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io/fs"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/blackfish9663/dustloom/internal/graph"
	"github.com/blackfish9663/dustloom/internal/layout"
	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/store"
)

// Limits on what one request returns.
const (
	defaultNodes = 600
	maxNodes     = 2000
	maxDepth     = 6
	maxLines     = 5000
)

// Server holds the root it serves and a cache of computed layouts.
type Server struct {
	root, version string
	mu            sync.Mutex
	layouts       map[string][]layout.Vec3
}

// Handler returns the UI and API handler. assets is the built web bundle.
func Handler(root, version string, assets fs.FS) http.Handler {
	s := &Server{root: root, version: version, layouts: map[string][]layout.Vec3{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/meta", s.meta)
	mux.HandleFunc("GET /api/graph", s.graph)
	mux.HandleFunc("GET /api/entity", s.entity)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/path", s.path)
	mux.HandleFunc("GET /api/problems", s.problems)
	mux.HandleFunc("GET /api/source", s.source)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such API endpoint")
	})
	mux.Handle("/", spa(assets))
	return localOnly(mux)
}

// localOnly rejects requests whose Host is not a loopback name, so a web page
// on another site cannot read the API through DNS rebinding.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		switch strings.Trim(host, "[]") {
		case "127.0.0.1", "localhost", "::1":
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "Dustloom only answers requests for localhost", http.StatusForbidden)
		}
	})
}

// spa serves the bundle's files, and index.html for any other path, so
// shareable URLs work when opened directly.
func spa(assets fs.FS) http.Handler {
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if info, err := fs.Stat(assets, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(assets, "index.html")
		if err != nil {
			http.Error(w, "the UI bundle is missing; build it with 'npm run build' in web/", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// IndexState tells the UI how fresh the graph is.
type IndexState struct {
	Path    string   `json:"path"`
	Stale   bool     `json:"stale"`
	Changed []string `json:"changed,omitempty"`
	Hint    string   `json:"hint,omitempty"`
	stamp   string   // changes whenever the index is rewritten
}

type loaded struct {
	workspace *loom.Workspace
	graph     *graph.Graph
	index     IndexState
}

// load reads the index; on failure it writes the error response.
func (s *Server) load(w http.ResponseWriter) (*loaded, bool) {
	path := store.Path(s.root)
	db, err := store.OpenReadOnly(path)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Sprintf("%v (run 'dustloom index %s')", err, s.root))
		return nil, false
	}
	defer db.Close()
	workspace, err := db.Workspace()
	if err == nil {
		workspace.Root = s.root
	}
	var changed []string
	if err == nil {
		changed, err = db.Stale()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	state := IndexState{Path: path, Stale: len(changed) > 0}
	if state.Stale {
		state.Changed = changed[:min(len(changed), 20)]
		state.Hint = "dustloom index " + s.root
	}
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(path + suffix); err == nil {
			state.stamp += fmt.Sprintf("%d/%d;", info.Size(), info.ModTime().UnixNano())
		}
	}
	return &loaded{workspace: workspace, graph: graph.New(workspace), index: state}, true
}

// Source is a position in a .loom file.
type Source struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
}

func sourceOf(source loom.Source) *Source {
	if source.Path == "" {
		return nil
	}
	return &Source{File: source.Path, Line: source.Line}
}

func key(e loom.Entity) string { return e.Kind + ":" + e.ID }

// facets lists the values the UI can filter on.
type facets struct {
	Kinds      []string `json:"kinds"`
	Systems    []string `json:"systems"`
	Envs       []string `json:"envs"`
	Clusters   []string `json:"clusters"`
	Namespaces []string `json:"namespaces"`
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	sets := map[string]map[string]bool{"kind": {}, "system": {}, "env": {}, "cluster": {}, "namespace": {}}
	add := func(set, value string) {
		if value != "" {
			sets[set][value] = true
		}
	}
	for _, e := range l.workspace.Entities {
		add("kind", e.Kind)
		add("system", e.System)
		for _, d := range e.Deploy {
			add("env", d.Env)
			add("cluster", d.Cluster)
			add("namespace", d.Namespace)
		}
	}
	sorted := func(set string) []string {
		values := []string{}
		for value := range sets[set] {
			values = append(values, value)
		}
		slices.Sort(values)
		return values
	}
	writeJSON(w, map[string]any{
		"root": s.root, "version": s.version, "index": l.index,
		"entities": len(l.workspace.Entities), "dangling": l.workspace.Dangling(), "edges": len(l.workspace.Edges),
		"facets": facets{sorted("kind"), sorted("system"), sorted("env"), sorted("cluster"), sorted("namespace")},
	})
}

// filter selects entities by the query's kind, system, env, cluster, and
// namespace parameters.
type filter struct{ kind, system, env, cluster, namespace string }

func filterOf(r *http.Request) filter {
	q := r.URL.Query()
	return filter{q.Get("kind"), q.Get("system"), q.Get("env"), q.Get("cluster"), q.Get("namespace")}
}

func (f filter) match(e loom.Entity) bool {
	if f.kind != "" && e.Kind != f.kind || f.system != "" && e.System != f.system ||
		f.env != "" && !e.InEnvironment(f.env) {
		return false
	}
	return (f.cluster == "" || slices.ContainsFunc(e.Deploy, func(d loom.Deploy) bool { return d.Cluster == f.cluster })) &&
		(f.namespace == "" || slices.ContainsFunc(e.Deploy, func(d loom.Deploy) bool { return d.Namespace == f.namespace }))
}

type graphNode struct {
	Key      string      `json:"key"`
	Kind     string      `json:"kind"`
	ID       string      `json:"id"`
	Name     string      `json:"name,omitempty"`
	System   string      `json:"system,omitempty"`
	Dangling bool        `json:"dangling,omitempty"`
	Degree   int         `json:"degree"`
	Distance int         `json:"distance,omitempty"` // hops from the focus entity
	Position layout.Vec3 `json:"position"`
}

type graphEdge struct {
	From string `json:"from"`
	Type string `json:"type"`
	To   string `json:"to"`
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return max(lo, min(hi, value))
}

// graph returns the nodes and edges to draw, with their positions. Without
// focus it returns every entity that matches the filters; with focus, the
// entities within depth hops of it, in the chosen direction. Larger results
// keep the most connected entities.
func (s *Server) graph(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := filterOf(r)
	focus := q.Get("focus")
	depth := intParam(r, "depth", 2, 1, maxDepth)
	limit := intParam(r, "limit", defaultNodes, 1, maxNodes)

	distance := map[string]int{}
	if focus != "" {
		start, exists := l.graph.Entity(focus)
		if !exists {
			writeError(w, http.StatusNotFound, fmt.Sprintf("entity %q not found", focus))
			return
		}
		if f.env != "" && !start.InEnvironment(f.env) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("%s is not deployed in %s", key(start), f.env))
			return
		}
		distance[focus] = 0
		direction := q.Get("dir")
		for _, up := range []bool{false, true} {
			if direction == "down" && up || direction == "up" && !up {
				continue
			}
			for _, reached := range l.graph.Reach(focus, f.env, up, depth) {
				if f.match(reached.Entity) {
					if d, seen := distance[reached.Entity.ID]; !seen || reached.Distance < d {
						distance[reached.Entity.ID] = reached.Distance
					}
				}
			}
		}
	} else {
		for id, e := range l.workspace.Entities {
			if f.match(e) {
				distance[id] = 0
			}
		}
	}

	degree := map[string]int{}
	var edges []loom.Edge
	for _, e := range l.workspace.Edges {
		_, from := distance[e.From]
		_, to := distance[e.To]
		if from && to && (f.env == "" || loom.EdgeApplies(l.workspace.Entities[e.From], l.workspace.Entities[e.To], e.Properties.Env, f.env)) {
			edges = append(edges, e)
			degree[e.From]++
			degree[e.To]++
		}
	}
	if focus != "" {
		// Traversals follow data flows from the focus only (see graph.Reach), so
		// draw those that connect it to what is shown.
		for _, e := range slices.Concat(l.graph.DataSources(focus, f.env), l.graph.DataReaders(focus, f.env)) {
			_, from := distance[e.From]
			_, to := distance[e.To]
			if from && to {
				edges = append(edges, e)
				degree[e.From]++
				degree[e.To]++
			}
		}
	}

	ids := make([]string, 0, len(distance))
	for id := range distance {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(distance[a], distance[b]), cmp.Compare(degree[b], degree[a]), cmp.Compare(a, b))
	})
	total := len(ids)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	slices.Sort(ids)
	index := map[string]int{}
	nodes := make([]layout.Node, len(ids))
	for i, id := range ids {
		index[id] = i
		nodes[i] = layout.Node{ID: id, Group: l.workspace.Entities[id].System}
	}
	outEdges := []graphEdge{}
	var layoutEdges []layout.Edge
	for _, e := range edges {
		from, okFrom := index[e.From]
		to, okTo := index[e.To]
		if okFrom && okTo {
			layoutEdges = append(layoutEdges, layout.Edge{From: from, To: to})
			outEdges = append(outEdges, graphEdge{From: key(l.workspace.Entities[e.From]), Type: e.Type, To: key(l.workspace.Entities[e.To])})
		}
	}
	positions := s.place(l.index.stamp, nodes, layoutEdges)

	outNodes := make([]graphNode, len(ids))
	for i, id := range ids {
		e := l.workspace.Entities[id]
		outNodes[i] = graphNode{Key: key(e), Kind: e.Kind, ID: e.ID, Name: e.Name, System: e.System, Dangling: e.Dangling,
			Degree: degree[id], Distance: distance[id], Position: positions[i]}
	}
	writeJSON(w, map[string]any{"nodes": outNodes, "edges": outEdges, "total": total, "truncated": total > len(ids), "index": l.index})
}

// place returns cached positions for the same index and node set.
func (s *Server) place(stamp string, nodes []layout.Node, edges []layout.Edge) []layout.Vec3 {
	h := fnv.New64a()
	fmt.Fprint(h, stamp)
	for _, n := range nodes {
		fmt.Fprint(h, n.ID, "\x00", n.Group, "\x00")
	}
	for _, e := range edges {
		fmt.Fprint(h, e.From, ",", e.To, ";")
	}
	cacheKey := strconv.FormatUint(h.Sum64(), 36)
	s.mu.Lock()
	defer s.mu.Unlock()
	if positions, ok := s.layouts[cacheKey]; ok {
		return positions
	}
	positions := layout.Place(nodes, edges)
	if len(s.layouts) > 64 {
		s.layouts = map[string][]layout.Vec3{}
	}
	s.layouts[cacheKey] = positions
	return positions
}

type entityRef struct {
	Key      string  `json:"key"`
	Kind     string  `json:"kind"`
	ID       string  `json:"id"`
	Name     string  `json:"name,omitempty"`
	Dangling bool    `json:"dangling,omitempty"`
	Source   *Source `json:"source,omitempty"`
}

type edgeRef struct {
	From   string              `json:"from"`
	Type   string              `json:"type"`
	To     string              `json:"to"`
	Link   loom.LinkProperties `json:"link"`
	Source *Source             `json:"source,omitempty"`
}

type neighbor struct {
	Entity entityRef `json:"entity"`
	Edge   edgeRef   `json:"edge"`
}

func (l *loaded) ref(e loom.Entity) entityRef {
	return entityRef{Key: key(e), Kind: e.Kind, ID: e.ID, Name: e.Name, Dangling: e.Dangling, Source: sourceOf(l.graph.Source(e.ID))}
}

func (l *loaded) edge(e loom.Edge) edgeRef {
	return edgeRef{From: key(l.workspace.Entities[e.From]), Type: e.Type, To: key(l.workspace.Entities[e.To]),
		Link: e.Properties, Source: sourceOf(e.Declared)}
}

func (s *Server) entity(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	id, env := r.URL.Query().Get("id"), r.URL.Query().Get("env")
	e, exists := l.graph.Entity(id)
	if !exists {
		writeError(w, http.StatusNotFound, fmt.Sprintf("entity %q not found", id))
		return
	}
	dependencies, dependents := []neighbor{}, []neighbor{}
	for _, edge := range l.graph.Dependencies(id, env) {
		dependencies = append(dependencies, neighbor{l.ref(l.workspace.Entities[edge.To]), l.edge(edge)})
	}
	for _, edge := range l.graph.DataSources(id, env) {
		dependencies = append(dependencies, neighbor{l.ref(l.workspace.Entities[edge.To]), l.edge(edge)})
	}
	for _, edge := range l.graph.Dependents(id, env) {
		dependents = append(dependents, neighbor{l.ref(l.workspace.Entities[edge.From]), l.edge(edge)})
	}
	for _, edge := range l.graph.DataReaders(id, env) {
		dependents = append(dependents, neighbor{l.ref(l.workspace.Entities[edge.From]), l.edge(edge)})
	}
	affected := len(l.graph.Reach(id, env, true, maxDepth))
	writeJSON(w, map[string]any{"key": key(e), "entity": e, "source": sourceOf(l.graph.Source(id)),
		"dependencies": dependencies, "dependents": dependents, "affected": affected})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	f := filterOf(r)
	limit := intParam(r, "limit", 20, 1, 100)
	results := []entityRef{}
	for _, e := range l.graph.Search(graph.Query{Text: r.URL.Query().Get("q")}) {
		if f.match(e) && len(results) < limit {
			results = append(results, l.ref(e))
		}
	}
	writeJSON(w, results)
}

func (s *Server) path(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	from, to, env := q.Get("from"), q.Get("to"), q.Get("env")
	for _, id := range []string{from, to} {
		if _, exists := l.graph.Entity(id); !exists {
			writeError(w, http.StatusNotFound, fmt.Sprintf("entity %q not found", id))
			return
		}
	}
	direction := "forward"
	paths, _ := l.graph.Paths(from, to, env, 10, 5)
	if len(paths) == 0 {
		direction = "reverse"
		paths, _ = l.graph.Paths(to, from, env, 10, 5)
	}
	if len(paths) == 0 {
		direction = "none"
	}
	out := [][]edgeRef{}
	for _, path := range paths {
		refs := []edgeRef{}
		for _, e := range path {
			refs = append(refs, l.edge(e))
		}
		out = append(out, refs)
	}
	writeJSON(w, map[string]any{"direction": direction, "paths": out})
}

type problem struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Entity   string `json:"entity,omitempty"`
	Message  string `json:"message"`
}

// problems validates the files on disk, as 'dustloom check' does.
func (s *Server) problems(w http.ResponseWriter, r *http.Request) {
	workspace, found := loom.IndexRoot(s.root)
	out := []problem{}
	errors := 0
	for _, p := range found {
		severity := "warning"
		if !p.Warning {
			severity = "error"
			errors++
		}
		out = append(out, problem{Severity: severity, Code: string(p.Code), File: p.Path, Line: p.Line, Entity: p.EntityID, Message: p.Text()})
	}
	differs := true
	if db, err := store.OpenReadOnly(store.Path(s.root)); err == nil {
		indexed, err := db.Workspace()
		db.Close()
		differs = err != nil || !loom.Compare(indexed, workspace).Empty()
	}
	writeJSON(w, map[string]any{"ok": errors == 0, "errors": errors, "warnings": len(out) - errors,
		"problems": out, "index_differs": differs})
}

// source returns the lines of an indexed .loom file. Only files in the index
// can be read.
func (s *Server) source(w http.ResponseWriter, r *http.Request) {
	l, ok := s.load(w)
	if !ok {
		return
	}
	file := r.URL.Query().Get("file")
	known := false
	for _, source := range l.workspace.Sources {
		if source.Path == file {
			known = true
			break
		}
	}
	if !known {
		writeError(w, http.StatusNotFound, "not an indexed .loom file")
		return
	}
	f, err := os.Open(file)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	defer f.Close()
	lines := []string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() && len(lines) < maxLines {
		lines = append(lines, scanner.Text())
	}
	writeJSON(w, map[string]any{"file": file, "lines": lines})
}

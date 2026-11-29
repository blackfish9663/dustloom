// Package graph answers traversal questions over a loaded workspace: search,
// neighbors, transitive dependents, and paths. Every walk is bounded.
package graph

import (
	"cmp"
	"slices"
	"strings"

	"github.com/blackfish9663/dustloom/internal/loom"
)

// Graph indexes a workspace's edges by both ends.
type Graph struct {
	workspace *loom.Workspace
	out       map[string][]loom.Edge // by From id
	in        map[string][]loom.Edge // by To id
	flowOut   map[string][]loom.Edge // by From id: the reader
	flowIn    map[string][]loom.Edge // by To id: the writer
	names     map[string][]string    // resource names each entity uses or holds, for search
}

// New builds a graph. Adjacency lists are sorted by edge type, then the other
// end's id, so results are deterministic.
func New(workspace *loom.Workspace) *Graph {
	g := &Graph{workspace: workspace, out: map[string][]loom.Edge{}, in: map[string][]loom.Edge{}, names: map[string][]string{},
		flowOut: map[string][]loom.Edge{}, flowIn: map[string][]loom.Edge{}}
	for _, flow := range loom.Flows(workspace) { // sorted by From, then To
		g.flowOut[flow.From] = append(g.flowOut[flow.From], flow)
		g.flowIn[flow.To] = append(g.flowIn[flow.To], flow)
	}
	for _, edges := range g.flowIn {
		slices.SortStableFunc(edges, func(a, b loom.Edge) int { return cmp.Compare(a.From, b.From) })
	}
	for _, edge := range workspace.Edges {
		g.out[edge.From] = append(g.out[edge.From], edge)
		g.in[edge.To] = append(g.in[edge.To], edge)
		for _, resource := range Resources(edge) {
			g.names[edge.From] = append(g.names[edge.From], resource.Name)
			g.names[edge.To] = append(g.names[edge.To], resource.Name)
		}
	}
	for _, edges := range g.out {
		slices.SortFunc(edges, func(a, b loom.Edge) int { return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.To, b.To)) })
	}
	for _, edges := range g.in {
		slices.SortFunc(edges, func(a, b loom.Edge) int { return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.From, b.From)) })
	}
	return g
}

// Entity returns an entity by id.
func (g *Graph) Entity(id string) (loom.Entity, bool) {
	entity, ok := g.workspace.Entities[id]
	return entity, ok
}

// Source returns where an entity is declared; empty for a dangling placeholder.
func (g *Graph) Source(id string) loom.Source { return g.workspace.Sources[id] }

// applies reports whether an edge exists in env ("" means every environment).
func (g *Graph) applies(edge loom.Edge, env string) bool {
	if env == "" {
		return true
	}
	return loom.EdgeApplies(g.workspace.Entities[edge.From], g.workspace.Entities[edge.To], edge.Properties.Env, env)
}

func (g *Graph) filter(edges []loom.Edge, env string) []loom.Edge {
	result := []loom.Edge{}
	for _, edge := range edges {
		if g.applies(edge, env) {
			result = append(result, edge)
		}
	}
	return result
}

// Dependencies returns the edges leaving an entity: what it calls or uses.
func (g *Graph) Dependencies(id, env string) []loom.Edge { return g.filter(g.out[id], env) }

// Dependents returns the edges entering an entity: who calls or uses it.
func (g *Graph) Dependents(id, env string) []loom.Edge { return g.filter(g.in[id], env) }

// DataSources returns the DATA_FROM edges leaving an entity: the writers of
// what it reads or consumes (see loom.Flows).
func (g *Graph) DataSources(id, env string) []loom.Edge { return g.filter(g.flowOut[id], env) }

// DataReaders returns the DATA_FROM edges entering an entity: the readers of
// what it writes or publishes.
func (g *Graph) DataReaders(id, env string) []loom.Edge { return g.filter(g.flowIn[id], env) }

// walkEdges returns what traversals follow from an entity: its declared
// edges and, with flows, then its data flows. Down, an entity depends on what
// it calls or uses and on the writers of what it reads; up, on it depend its
// callers and users and the readers of what it writes.
//
// Traversals follow flows only from their start. Services that exchange
// events form cycles (orders publishes to dispatch, which publishes back), so
// following flows further would connect almost everything to everything.
func (g *Graph) walkEdges(id, env string, up, flows bool) []loom.Edge {
	if up {
		if flows {
			return append(g.Dependents(id, env), g.DataReaders(id, env)...)
		}
		return g.Dependents(id, env)
	}
	if flows {
		return append(g.Dependencies(id, env), g.DataSources(id, env)...)
	}
	return g.Dependencies(id, env)
}

// Query selects entities. Empty fields match everything.
type Query struct {
	Text    string // every word must appear in the entity's kind, id, name, description, system, owner, tags, kind-specific fields, or the names its links use or point to (topics, tables, endpoints…)
	Kind    string
	System  string
	Env     string
	Cluster string
}

// Search returns the matching entities, sorted by kind and id.
func (g *Graph) Search(q Query) []loom.Entity {
	words := strings.Fields(strings.ToLower(q.Text))
	result := []loom.Entity{}
	for _, e := range g.workspace.Entities {
		if q.Kind != "" && e.Kind != q.Kind ||
			q.System != "" && e.System != q.System ||
			q.Env != "" && !e.InEnvironment(q.Env) ||
			q.Cluster != "" && !slices.ContainsFunc(e.Deploy, func(d loom.Deploy) bool { return d.Cluster == q.Cluster }) {
			continue
		}
		text := strings.ToLower(strings.Join(slices.Concat([]string{
			e.Kind, e.ID, e.Name, e.Description, e.System, e.Owner, e.Language, e.URL, e.Framework, e.Mode,
		}, e.Tags, g.names[e.ID]), " "))
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			result = append(result, e)
		}
	}
	slices.SortFunc(result, func(a, b loom.Entity) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID)) })
	return result
}

// Reached is an entity found by Reach, with its distance in hops from the
// start and the edge through which it was first reached.
type Reached struct {
	Entity   loom.Entity
	Distance int
	Via      loom.Edge
}

// Reach walks breadth-first up to maxDepth hops and returns every entity
// reached once, at its shortest distance, sorted by distance, kind, and id.
// With up, it follows edges backwards: the result is everything that
// depends on the start, directly or transitively. From the start only, it
// also follows data flows: the consumers of a topic it publishes and the
// readers of a table or key it writes depend on it (see walkEdges).
func (g *Graph) Reach(id, env string, up bool, maxDepth int) []Reached {
	seen := map[string]bool{id: true}
	result := []Reached{}
	frontier := []string{id}
	for distance := 1; distance <= maxDepth && len(frontier) > 0; distance++ {
		var next []string
		var level []Reached
		for _, current := range frontier {
			for _, edge := range g.walkEdges(current, env, up, distance == 1) {
				other := edge.To
				if up {
					other = edge.From
				}
				if seen[other] {
					continue
				}
				seen[other] = true
				next = append(next, other)
				level = append(level, Reached{Entity: g.workspace.Entities[other], Distance: distance, Via: edge})
			}
		}
		slices.SortFunc(level, func(a, b Reached) int {
			return cmp.Or(cmp.Compare(a.Entity.Kind, b.Entity.Kind), cmp.Compare(a.Entity.ID, b.Entity.ID))
		})
		result = append(result, level...)
		slices.Sort(next)
		frontier = next
	}
	return result
}

// Paths returns up to limit simple paths from one entity to another that
// follow edges forwards (from depends on to), each at most maxDepth edges
// long. The first edge may be a data flow (see walkEdges). Shorter paths come
// first. truncated reports whether more exist.
func (g *Graph) Paths(from, to, env string, maxDepth, limit int) (paths [][]loom.Edge, truncated bool) {
	var all [][]loom.Edge
	onPath := map[string]bool{from: true}
	var path []loom.Edge
	var walk func(current string)
	walk = func(current string) {
		if len(all) > 1000 { // bound the search on dense graphs
			return
		}
		for _, edge := range g.walkEdges(current, env, false, len(path) == 0) {
			if onPath[edge.To] {
				continue
			}
			path = append(path, edge)
			if edge.To == to {
				all = append(all, slices.Clone(path))
			} else if len(path) < maxDepth {
				onPath[edge.To] = true
				walk(edge.To)
				delete(onPath, edge.To)
			}
			path = path[:len(path)-1]
		}
	}
	walk(from)
	slices.SortStableFunc(all, func(a, b []loom.Edge) int { return cmp.Compare(len(a), len(b)) })
	if len(all) > limit {
		return all[:limit], true
	}
	return all, false
}

// Package mcpserver exposes the indexed graph to coding agents as read-only
// MCP tools with bounded results and source references.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/blackfish9663/dustloom/internal/graph"
	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/store"
)

const instructions = `Dustloom describes how services talk to each other across repositories:
apps call apps over HTTP; read or write Redis, Postgres, MySQL, and MongoDB; and publish to
or consume from Kafka and RabbitMQ. It is built from .loom files declared in each repository.

Edges point from the entity that starts the connection to its target:
"api-gateway HTTP orders" means api-gateway calls orders; "orders WRITES orders-db" means
orders writes to it; "loyalty CONSUMES kafka-events" means loyalty consumes from that cluster. So an entity's
dependencies are its outgoing edges, and the entities affected when it changes or fails
are its dependents (incoming edges, transitively).

get_blast_radius and trace_path also follow derived DATA_FROM edges from their start:
"payouts DATA_FROM orders" means payouts consumes a topic (or reads a queue, table,
collection, or Redis key) that orders produces or writes; "link.via" names the server and
the link lists the shared names. So the blast radius of a service includes the consumers
of what it publishes. Only the first hop follows DATA_FROM, because event-driven services
form cycles that would otherwise connect everything.

Topics, queues, exchanges, tables, collections, Redis keys, and HTTP endpoints are not
entities: they are named on links. find_usage answers who produces and consumes a topic,
who reads and writes a table, or who calls an endpoint.

Use search_architecture to find ids, get_entity and get_entity_neighbors for details,
find_usage before changing a topic, message, table, key layout, or endpoint,
get_blast_radius before changing or removing a service, trace_path to explain how two
services are connected, and check_architecture after editing .loom files.

Every result names the .loom file and line it comes from. Results come from the last
'dustloom index'; when "index.stale" is true, tell the user to run the command in
"index.hint" (or run it), then ask again.`

// Server answers MCP tool calls for one root.
type Server struct {
	root string
}

// New returns an MCP server for the indexed graph of root. The index is read
// on every call, so re-running 'dustloom index' takes effect immediately.
func New(root, version string) *mcp.Server {
	s := &Server{root: root}
	server := mcp.NewServer(&mcp.Implementation{Name: "dustloom", Title: "Dustloom", Version: version},
		&mcp.ServerOptions{Instructions: instructions})
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}

	addTool(server, &mcp.Tool{Name: "search_architecture", Annotations: readOnly,
		Description: "Find entities (apps, web-apps, and the Redis, Postgres, MySQL, MongoDB, Kafka, and RabbitMQ " +
			"servers they use) by words in their kind, id, name, description, owner, tags, or system, or in the " +
			"topics, tables, keys, and endpoints their links name, and filter by kind, system, environment, or " +
			"cluster. Use it to find the ids the other tools need. An empty query lists everything, up to the limit."}, s.search)
	addTool(server, &mcp.Tool{Name: "get_entity", Annotations: readOnly,
		Description: "Get every declared field of one entity (deployments, and links with their endpoints, keys, " +
			"tables, topics, and queues), where it is declared, and how many dependencies and dependents it has."}, s.getEntity)
	addTool(server, &mcp.Tool{Name: "get_entity_neighbors", Annotations: readOnly,
		Description: "Get an entity's direct dependencies (what it calls, reads, writes, publishes to, or consumes " +
			"from) and direct dependents (who does so to it), with the link details and the .loom line declaring each."}, s.neighbors)
	addTool(server, &mcp.Tool{Name: "get_blast_radius", Annotations: readOnly,
		Description: "List everything that depends on an entity, directly or through other services: what may " +
			"break if it fails, changes, or is removed. Each result says how many hops away it is and which edge " +
			"connects it, including the consumers and readers of what it publishes or writes (DATA_FROM edges, " +
			"first hop only). Use before changing or removing a service or server; for one topic, table, or " +
			"endpoint, use find_usage."}, s.blastRadius)
	addTool(server, &mcp.Tool{Name: "find_usage", Annotations: readOnly,
		Description: "Find who uses a named resource: who produces and consumes a Kafka topic, publishes to and " +
			"consumes a RabbitMQ exchange or queue, reads and writes a table, collection, database, or Redis key, " +
			"or calls an HTTP endpoint. Names match without case; a concrete key or path, such as order:42 or " +
			"GET /v1/orders/7, matches declared patterns such as order:* or GET /v1/orders/{id}. Give 'on' alone " +
			"to list every resource used on one entity, such as a Kafka cluster."}, s.findUsage)
	addTool(server, &mcp.Tool{Name: "trace_path", Annotations: readOnly,
		Description: "Find how two entities are connected: the paths of edges from one to the other, shortest " +
			"first; the first edge may be a DATA_FROM edge (data 'from' reads that the next entity writes). If " +
			"'from' does not depend on 'to', paths in the other direction are returned instead."}, s.tracePath)
	addTool(server, &mcp.Tool{Name: "check_architecture", Annotations: readOnly,
		Description: "Validate the .loom files on disk now (not the index) and list problems with stable codes, " +
			"files, and lines. Also reports whether the index differs from the files."}, s.check)
	return server
}

// addTool registers a tool with an output schema that knows the shapes Go
// reflection cannot see, such as consume entries.
func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	schema, err := jsonschema.For[Out](&jsonschema.ForOptions{TypeSchemas: typeSchemas})
	if err != nil {
		panic(fmt.Sprintf("output schema of %s: %v", tool.Name, err))
	}
	tool.OutputSchema = schema
	mcp.AddTool(server, tool, handler)
}

// typeSchemas describes types whose JSON differs from their Go fields.
// loom.Consumer is written as a topic name on Kafka links and as a queue entry
// on RabbitMQ links (see loom.Consumer.MarshalJSON).
var typeSchemas = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[loom.Consumer](): {
		Description: "a Kafka topic name, or a RabbitMQ queue entry",
		AnyOf: []*jsonschema.Schema{
			{Type: "string", Description: "Kafka topic"},
			{
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"queue":        {Type: "string"},
					"exchange":     {Type: "string"},
					"routing_keys": {Type: "array", Items: &jsonschema.Schema{Type: "string"}},
				},
				AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			},
		},
	},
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

// IndexState tells the client how fresh the graph it is reading is.
type IndexState struct {
	Path    string   `json:"path"`
	Stale   bool     `json:"stale" jsonschema:"true when indexed files changed or were deleted since the last index"`
	Changed []string `json:"changed,omitempty" jsonschema:"changed or deleted files (at most 20)"`
	Hint    string   `json:"hint,omitempty"`
}

// EntityRef identifies an entity in results.
type EntityRef struct {
	Kind         string   `json:"kind"`
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Description  string   `json:"description,omitempty"`
	System       string   `json:"system,omitempty"`
	Owner        string   `json:"owner,omitempty"`
	Environments []string `json:"environments,omitempty" jsonschema:"environments it is deployed in; absent when it counts as present in every environment"`
	Dangling     bool     `json:"dangling,omitempty" jsonschema:"true when no .loom file declares it: only links point to it"`
	Source       *Source  `json:"source,omitempty"`
}

// EdgeRef is one edge, always from the initiator to the target.
type EdgeRef struct {
	From   string              `json:"from" jsonschema:"kind:id of the entity that starts the connection"`
	Type   string              `json:"type" jsonschema:"HTTP, READS, WRITES, PUBLISHES, or CONSUMES; or DATA_FROM, derived: 'from' reads or consumes data that 'to' writes or publishes through link.via"`
	To     string              `json:"to" jsonschema:"kind:id of the target"`
	Link   loom.LinkProperties `json:"link" jsonschema:"declared details of the link: endpoints, access, database, tables, collections, keys, topics, publish and consume entries, group, vhost, via, environments, note"`
	Source *Source             `json:"source,omitempty" jsonschema:"the .loom line declaring the link; for DATA_FROM, the reader's link"`
}

type loaded struct {
	graph *graph.Graph
	index IndexState
}

// load reads the indexed graph and its freshness.
func (s *Server) load() (*loaded, error) {
	path := store.Path(s.root)
	db, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, fmt.Errorf("%v (run 'dustloom index %s')", err, s.root)
	}
	defer db.Close()
	workspace, err := db.Workspace()
	if err != nil {
		return nil, err
	}
	workspace.Root = s.root
	changed, err := db.Stale()
	if err != nil {
		return nil, err
	}
	state := IndexState{Path: path, Stale: len(changed) > 0}
	if state.Stale {
		state.Hint = fmt.Sprintf("dustloom index %s", s.root)
		state.Changed = changed[:min(len(changed), 20)]
	}
	return &loaded{graph: graph.New(workspace), index: state}, nil
}

func (l *loaded) entity(id string) (loom.Entity, error) {
	entity, ok := l.graph.Entity(id)
	if !ok {
		return loom.Entity{}, fmt.Errorf("entity %q not found; use search_architecture to find ids", id)
	}
	return entity, nil
}

func (l *loaded) ref(entity loom.Entity) EntityRef {
	ref := EntityRef{Kind: entity.Kind, ID: entity.ID, Name: entity.Name, Description: entity.Description,
		System: entity.System, Owner: entity.Owner, Dangling: entity.Dangling, Source: sourceOf(l.graph.Source(entity.ID))}
	if envs, all := entity.Environments(); !all {
		ref.Environments = envs
	}
	return ref
}

func (l *loaded) key(id string) string {
	entity, _ := l.graph.Entity(id)
	return entity.Kind + ":" + entity.ID
}

func (l *loaded) edge(edge loom.Edge) EdgeRef {
	return EdgeRef{From: l.key(edge.From), Type: edge.Type, To: l.key(edge.To), Link: edge.Properties, Source: sourceOf(edge.Declared)}
}

// bound clamps an optional limit to [1, max], using def when it is unset.
func bound(value, def, max int) int {
	switch {
	case value <= 0:
		return def
	case value > max:
		return max
	}
	return value
}

// SearchInput are the search_architecture arguments.
type SearchInput struct {
	Query   string `json:"query,omitempty" jsonschema:"words that must all appear (case-insensitive); empty matches everything"`
	Kind    string `json:"kind,omitempty" jsonschema:"app, web-app, redis, postgres, mysql, mongodb, kafka, or rabbitmq"`
	System  string `json:"system,omitempty"`
	Env     string `json:"env,omitempty" jsonschema:"only entities deployed in this environment, such as prod"`
	Cluster string `json:"cluster,omitempty"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum results, default 20, at most 100"`
}

// SearchOutput is the search_architecture result.
type SearchOutput struct {
	Entities  []EntityRef `json:"entities"`
	Total     int         `json:"total"`
	Truncated bool        `json:"truncated" jsonschema:"true when more entities match than were returned"`
	Index     IndexState  `json:"index"`
}

func (s *Server) search(_ context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, SearchOutput{}, err
	}
	matches := l.graph.Search(graph.Query{Text: in.Query, Kind: in.Kind, System: in.System, Env: in.Env, Cluster: in.Cluster})
	limit := bound(in.Limit, 20, 100)
	out := SearchOutput{Entities: []EntityRef{}, Total: len(matches), Truncated: len(matches) > limit, Index: l.index}
	for _, entity := range matches[:min(len(matches), limit)] {
		out.Entities = append(out.Entities, l.ref(entity))
	}
	return nil, out, nil
}

// EntityInput identifies one entity.
type EntityInput struct {
	ID string `json:"id" jsonschema:"entity id, such as orders"`
}

// EntityOutput is the get_entity result.
type EntityOutput struct {
	Entity       loom.Entity `json:"entity" jsonschema:"every declared field, as in the .loom file"`
	Source       *Source     `json:"source,omitempty"`
	Dependencies int         `json:"dependencies" jsonschema:"number of outgoing edges"`
	Dependents   int         `json:"dependents" jsonschema:"number of incoming edges"`
	Index        IndexState  `json:"index"`
}

func (s *Server) getEntity(_ context.Context, _ *mcp.CallToolRequest, in EntityInput) (*mcp.CallToolResult, EntityOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, EntityOutput{}, err
	}
	entity, err := l.entity(in.ID)
	if err != nil {
		return nil, EntityOutput{}, err
	}
	return nil, EntityOutput{Entity: entity, Source: sourceOf(l.graph.Source(in.ID)),
		Dependencies: len(l.graph.Dependencies(in.ID, "")), Dependents: len(l.graph.Dependents(in.ID, "")), Index: l.index}, nil
}

// NeighborsInput are the get_entity_neighbors arguments.
type NeighborsInput struct {
	ID  string `json:"id" jsonschema:"entity id"`
	Env string `json:"env,omitempty" jsonschema:"only links that exist in this environment"`
}

// Neighbor is a directly connected entity and the edge connecting it.
type Neighbor struct {
	Entity EntityRef `json:"entity"`
	Edge   EdgeRef   `json:"edge"`
}

// NeighborsOutput is the get_entity_neighbors result.
type NeighborsOutput struct {
	Entity       EntityRef  `json:"entity"`
	Dependencies []Neighbor `json:"dependencies" jsonschema:"entities this one calls, reads, writes, publishes to, or consumes from"`
	Dependents   []Neighbor `json:"dependents" jsonschema:"entities that do so to this one"`
	Index        IndexState `json:"index"`
}

func (s *Server) neighbors(_ context.Context, _ *mcp.CallToolRequest, in NeighborsInput) (*mcp.CallToolResult, NeighborsOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, NeighborsOutput{}, err
	}
	entity, err := l.entity(in.ID)
	if err != nil {
		return nil, NeighborsOutput{}, err
	}
	out := NeighborsOutput{Entity: l.ref(entity), Dependencies: []Neighbor{}, Dependents: []Neighbor{}, Index: l.index}
	for _, edge := range l.graph.Dependencies(in.ID, in.Env) {
		target, _ := l.graph.Entity(edge.To)
		out.Dependencies = append(out.Dependencies, Neighbor{Entity: l.ref(target), Edge: l.edge(edge)})
	}
	for _, edge := range l.graph.Dependents(in.ID, in.Env) {
		source, _ := l.graph.Entity(edge.From)
		out.Dependents = append(out.Dependents, Neighbor{Entity: l.ref(source), Edge: l.edge(edge)})
	}
	return nil, out, nil
}

// BlastRadiusInput are the get_blast_radius arguments.
type BlastRadiusInput struct {
	ID    string `json:"id" jsonschema:"entity that fails or changes"`
	Env   string `json:"env,omitempty" jsonschema:"only links that exist in this environment"`
	Depth int    `json:"depth,omitempty" jsonschema:"maximum hops, default 5, at most 10"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum results, default 50, at most 200"`
}

// Affected is an entity that depends on the start, directly or transitively.
type Affected struct {
	Entity   EntityRef `json:"entity"`
	Distance int       `json:"distance" jsonschema:"hops from the start; 1 means a direct dependent"`
	Via      EdgeRef   `json:"via" jsonschema:"the edge through which it depends: from this entity to one closer to the start"`
}

// BlastRadiusOutput is the get_blast_radius result.
type BlastRadiusOutput struct {
	Entity    EntityRef  `json:"entity"`
	Affected  []Affected `json:"affected" jsonschema:"nearest first"`
	Total     int        `json:"total"`
	Truncated bool       `json:"truncated" jsonschema:"true when more entities are affected than were returned"`
	Depth     int        `json:"depth"`
	Index     IndexState `json:"index"`
}

func (s *Server) blastRadius(_ context.Context, _ *mcp.CallToolRequest, in BlastRadiusInput) (*mcp.CallToolResult, BlastRadiusOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, BlastRadiusOutput{}, err
	}
	entity, err := l.entity(in.ID)
	if err != nil {
		return nil, BlastRadiusOutput{}, err
	}
	depth, limit := bound(in.Depth, 5, 10), bound(in.Limit, 50, 200)
	reached := l.graph.Reach(in.ID, in.Env, true, depth)
	out := BlastRadiusOutput{Entity: l.ref(entity), Affected: []Affected{}, Total: len(reached),
		Truncated: len(reached) > limit, Depth: depth, Index: l.index}
	for _, r := range reached[:min(len(reached), limit)] {
		out.Affected = append(out.Affected, Affected{Entity: l.ref(r.Entity), Distance: r.Distance, Via: l.edge(r.Via)})
	}
	return nil, out, nil
}

// UsageInput are the find_usage arguments.
type UsageInput struct {
	Name  string `json:"name,omitempty" jsonschema:"topic, exchange, queue, table, collection, database, Redis key, or endpoint ('GET /v1/orders/7' or '/v1/orders'); may be empty when 'on' is given"`
	On    string `json:"on,omitempty" jsonschema:"only resources of this entity id, such as kafka-events or orders-db"`
	Env   string `json:"env,omitempty" jsonschema:"only links that exist in this environment"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum results, default 50, at most 200"`
}

// Usage is one link's use of a resource.
type Usage struct {
	Resource string    `json:"resource" jsonschema:"endpoint, key, database, table, collection, topic, exchange, or queue"`
	Name     string    `json:"name" jsonschema:"as declared, which may be a pattern"`
	On       string    `json:"on" jsonschema:"kind:id of the entity it belongs to"`
	Role     string    `json:"role" jsonschema:"what 'by' does: calls, writes, reads and writes, publishes, reads, or consumes"`
	By       EntityRef `json:"by"`
	Detail   string    `json:"detail,omitempty" jsonschema:"consumer group, routing keys, or queue binding"`
	Source   *Source   `json:"source,omitempty" jsonschema:"the .loom line declaring the link"`
}

// UsageOutput is the find_usage result.
type UsageOutput struct {
	Uses      []Usage    `json:"uses" jsonschema:"grouped by entity, resource, and name; writers and publishers before readers and consumers"`
	Total     int        `json:"total"`
	Truncated bool       `json:"truncated"`
	Index     IndexState `json:"index"`
}

func (s *Server) findUsage(_ context.Context, _ *mcp.CallToolRequest, in UsageInput) (*mcp.CallToolResult, UsageOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, UsageOutput{}, err
	}
	if in.Name == "" && in.On == "" {
		return nil, UsageOutput{}, errors.New("give a name, an 'on' entity, or both")
	}
	if in.On != "" {
		if _, err := l.entity(in.On); err != nil {
			return nil, UsageOutput{}, err
		}
	}
	uses := l.graph.Usage(in.Name, in.On, in.Env)
	limit := bound(in.Limit, 50, 200)
	out := UsageOutput{Uses: []Usage{}, Total: len(uses), Truncated: len(uses) > limit, Index: l.index}
	for _, use := range uses[:min(len(uses), limit)] {
		out.Uses = append(out.Uses, Usage{Resource: use.Kind, Name: use.Name, On: use.On.Kind + ":" + use.On.ID,
			Role: use.Role, By: l.ref(use.By), Detail: use.Detail, Source: sourceOf(use.Declared)})
	}
	return nil, out, nil
}

// PathInput are the trace_path arguments.
type PathInput struct {
	From     string `json:"from" jsonschema:"entity id"`
	To       string `json:"to" jsonschema:"entity id"`
	Env      string `json:"env,omitempty" jsonschema:"only links that exist in this environment"`
	MaxDepth int    `json:"max_depth,omitempty" jsonschema:"maximum edges per path, default 6, at most 10"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum paths, default 5, at most 20"`
}

// PathOutput is the trace_path result.
type PathOutput struct {
	Direction string      `json:"direction" jsonschema:"forward: 'from' depends on 'to'; reverse: 'to' depends on 'from'; none: no path within max_depth"`
	Paths     [][]EdgeRef `json:"paths" jsonschema:"each path is a list of edges, in order along the path; shortest first"`
	Truncated bool        `json:"truncated"`
	Index     IndexState  `json:"index"`
}

func (s *Server) tracePath(_ context.Context, _ *mcp.CallToolRequest, in PathInput) (*mcp.CallToolResult, PathOutput, error) {
	l, err := s.load()
	if err != nil {
		return nil, PathOutput{}, err
	}
	for _, id := range []string{in.From, in.To} {
		if _, err := l.entity(id); err != nil {
			return nil, PathOutput{}, err
		}
	}
	if in.From == in.To {
		return nil, PathOutput{}, errors.New("from and to are the same entity")
	}
	maxDepth, limit := bound(in.MaxDepth, 6, 10), bound(in.Limit, 5, 20)
	out := PathOutput{Direction: "forward", Paths: [][]EdgeRef{}, Index: l.index}
	paths, truncated := l.graph.Paths(in.From, in.To, in.Env, maxDepth, limit)
	if len(paths) == 0 {
		out.Direction = "reverse"
		paths, truncated = l.graph.Paths(in.To, in.From, in.Env, maxDepth, limit)
	}
	if len(paths) == 0 {
		out.Direction = "none"
	}
	out.Truncated = truncated
	for _, path := range paths {
		refs := []EdgeRef{}
		for _, edge := range path {
			refs = append(refs, l.edge(edge))
		}
		out.Paths = append(out.Paths, refs)
	}
	return nil, out, nil
}

// CheckInput are the check_architecture arguments.
type CheckInput struct {
	Strict bool `json:"strict,omitempty" jsonschema:"count warnings, such as dangling links, as errors"`
}

// Problem is one validation problem.
type Problem struct {
	Severity   string `json:"severity" jsonschema:"error or warning"`
	Code       string `json:"code" jsonschema:"stable code, such as dangling-link"`
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	EntityKind string `json:"entity_kind,omitempty"`
	Entity     string `json:"entity,omitempty"`
	Message    string `json:"message"`
}

// CheckOutput is the check_architecture result.
type CheckOutput struct {
	OK           bool      `json:"ok"`
	Entities     int       `json:"entities"`
	Dangling     int       `json:"dangling"`
	Edges        int       `json:"edges"`
	Errors       int       `json:"errors"`
	Warnings     int       `json:"warnings"`
	Problems     []Problem `json:"problems" jsonschema:"at most 100"`
	Truncated    bool      `json:"truncated"`
	IndexDiffers bool      `json:"index_differs" jsonschema:"true when the files declare something the index does not have, or the other way round; run 'dustloom index' to update it"`
	IndexHint    string    `json:"index_hint,omitempty"`
}

func (s *Server) check(_ context.Context, _ *mcp.CallToolRequest, in CheckInput) (*mcp.CallToolResult, CheckOutput, error) {
	workspace, problems := loom.IndexRoot(s.root)
	out := CheckOutput{Entities: len(workspace.Entities), Dangling: workspace.Dangling(), Edges: len(workspace.Edges),
		Problems: []Problem{}, Truncated: len(problems) > 100}
	for i, problem := range problems {
		severity := "error"
		if problem.Warning && !in.Strict {
			severity = "warning"
			out.Warnings++
		} else {
			out.Errors++
		}
		if i < 100 {
			out.Problems = append(out.Problems, Problem{Severity: severity, Code: string(problem.Code), File: problem.Path,
				Line: problem.Line, EntityKind: problem.EntityKind, Entity: problem.EntityID, Message: problem.Message})
		}
	}
	out.OK = out.Errors == 0

	if db, err := store.OpenReadOnly(store.Path(s.root)); err != nil {
		out.IndexDiffers = true
	} else {
		indexed, err := db.Workspace()
		db.Close()
		out.IndexDiffers = err != nil || !loom.Compare(indexed, workspace).Empty()
	}
	if out.IndexDiffers {
		out.IndexHint = fmt.Sprintf("dustloom index %s", s.root)
		if !out.OK {
			out.IndexHint = "fix the errors, then run " + out.IndexHint
		}
	}
	return nil, out, nil
}

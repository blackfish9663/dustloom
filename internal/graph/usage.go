package graph

import (
	"cmp"
	"slices"
	"strings"

	"github.com/blackfish9663/dustloom/internal/loom"
)

// Resource is a named thing on an entity that a link uses: an endpoint of an
// app, a Redis key pattern, a database, table, or collection, a Kafka topic,
// or a RabbitMQ exchange or queue.
type Resource struct {
	Kind   string // endpoint, key, database, table, collection, topic, exchange, or queue
	Name   string // as declared
	Detail string // such as "group billing" or "routing keys order.created"
}

// Resources returns what an edge's link names, in declaration order.
func Resources(edge loom.Edge) []Resource {
	p := edge.Properties
	var result []Resource
	add := func(kind, detail string, names ...string) {
		for _, name := range names {
			result = append(result, Resource{Kind: kind, Name: name, Detail: detail})
		}
	}
	switch edge.Type {
	case "HTTP":
		add("endpoint", "", p.Endpoints...)
	case "READS", "WRITES":
		if p.Database != "" {
			add("database", "", p.Database)
		}
		add("table", "", p.Tables...)
		add("collection", "", p.Collections...)
		add("key", "", p.Keys...)
	case "PUBLISHES":
		add("topic", "", p.Produce...)
		for _, entry := range p.Publish {
			if entry.Exchange != "" {
				add("exchange", keysDetail("routing keys", entry.RoutingKeys), entry.Exchange)
			} else {
				add("queue", "through the default exchange", entry.Queue)
			}
		}
	case "CONSUMES":
		group := ""
		if p.Group != "" {
			group = "group " + p.Group
		}
		for _, entry := range p.Consume {
			if entry.Topic != "" {
				add("topic", group, entry.Topic)
				continue
			}
			binding := ""
			if entry.Exchange != "" {
				binding = "bound to exchange " + entry.Exchange
				if len(entry.RoutingKeys) > 0 {
					binding += " (" + strings.Join(entry.RoutingKeys, ", ") + ")"
				}
			}
			add("queue", binding, entry.Queue)
			if entry.Exchange != "" {
				add("exchange", "through queue "+entry.Queue+keysDetail(", routing keys", entry.RoutingKeys), entry.Exchange)
			}
		}
	}
	return result
}

func keysDetail(label string, keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	return label + " " + strings.Join(keys, ", ")
}

// Use is one link's use of a resource.
type Use struct {
	Resource
	On       loom.Entity // the entity the resource belongs to: the link's target
	By       loom.Entity // the entity whose link uses it
	Role     string      // calls, writes, reads and writes, publishes, reads, or consumes
	Declared loom.Source // the link
}

var roles = map[string]string{
	"HTTP": "calls", "WRITES": "writes", "PUBLISHES": "publishes", "READS": "reads", "CONSUMES": "consumes",
}

// roleOrder puts the side that creates data before the side that uses it.
var roleOrder = map[string]int{"calls": 0, "writes": 1, "reads and writes": 1, "publishes": 1, "reads": 2, "consumes": 2}

// Usage returns every use of resources named name, on any entity or, when on
// is not empty, on that entity only. An empty name matches every resource of
// on. Results are sorted by entity, resource, name, role (writers first), and
// user.
func (g *Graph) Usage(name, on, env string) []Use {
	result := []Use{}
	type useKey struct {
		resource Resource
		by       string
		declared loom.Source
	}
	index := map[useKey]int{}
	for _, edge := range g.workspace.Edges {
		if on != "" && edge.To != on || !g.applies(edge, env) {
			continue
		}
		for _, resource := range Resources(edge) {
			if name != "" && !loom.NameMatches(resource.Kind, resource.Name, name) {
				continue
			}
			use := Use{Resource: resource, On: g.workspace.Entities[edge.To], By: g.workspace.Entities[edge.From],
				Role: roles[edge.Type], Declared: edge.Declared}
			// A readwrite link creates a READS and a WRITES edge: report it once.
			key := useKey{use.Resource, use.By.ID, use.Declared}
			if i, seen := index[key]; seen {
				result[i].Role = "reads and writes"
				continue
			}
			index[key] = len(result)
			result = append(result, use)
		}
	}
	slices.SortStableFunc(result, func(a, b Use) int {
		return cmp.Or(cmp.Compare(a.On.ID, b.On.ID), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name),
			cmp.Compare(roleOrder[a.Role], roleOrder[b.Role]), cmp.Compare(a.By.ID, b.By.ID))
	})
	return result
}

package loom

import (
	"cmp"
	"slices"
	"strings"
)

// DataFrom is the type of derived edges. "A DATA_FROM B" means A reads or
// consumes data that B writes or publishes, through a resource both name on
// one server: a Kafka topic, a RabbitMQ queue or exchange, or a table,
// collection, or Redis key. Like every edge, it points from the entity that
// depends to the one it depends on.
const DataFrom = "DATA_FROM"

// Flows derives DATA_FROM edges from the declared edges: one per reader,
// writer, server, and reader link. Each carries the reader's link (Declared),
// the server it flows through (Properties.Via), the resource names they share
// (Tables, Collections, Keys, or Consume), and, when the flow exists in only
// some environments, those environments (Properties.Env).
//
// Flows are not declared, so they are not stored in the index; traversals
// (blast radius, trace, paths) add them so that a producer reaches its
// consumers and a writer its readers.
func Flows(w *Workspace) []Edge {
	envs := w.environmentNames()
	byServer := map[string][]Edge{}
	for _, edge := range w.Edges {
		switch edge.Type {
		case "WRITES", "PUBLISHES", "READS", "CONSUMES":
			byServer[edge.To] = append(byServer[edge.To], edge)
		}
	}
	var result []Edge
	for server, edges := range byServer {
		var writers []Edge
		for _, edge := range edges {
			if edge.Type == "WRITES" || edge.Type == "PUBLISHES" {
				writers = append(writers, edge)
			}
		}
		index := newWriterIndex(writers)
		for _, reader := range edges {
			if reader.Type != "READS" && reader.Type != "CONSUMES" {
				continue
			}
			var flows []Edge             // of this reader link
			byWriter := map[string]int{} // index in flows
			for _, i := range index.candidates(reader.Properties) {
				writer := writers[i]
				if writer.From == reader.From || !writes(writer.Type, reader.Type) {
					continue
				}
				shared, ok := sharedNames(writer.Properties, reader.Properties)
				if !ok {
					continue
				}
				env, exists := w.flowEnv(writer, reader, envs)
				if !exists {
					continue
				}
				shared.Via, shared.Env = server, env
				i, seen := byWriter[writer.From]
				if !seen {
					byWriter[writer.From] = len(flows)
					flows = append(flows, Edge{From: reader.From, Type: DataFrom, To: writer.From, Declared: reader.Declared, Properties: shared})
					continue
				}
				// The writer has two links to this server, such as two databases: merge.
				merged := &flows[i].Properties
				merged.Tables = union(merged.Tables, shared.Tables)
				merged.Collections = union(merged.Collections, shared.Collections)
				merged.Keys = union(merged.Keys, shared.Keys)
				for _, c := range shared.Consume {
					if !slices.ContainsFunc(merged.Consume, func(m Consumer) bool { return m.Topic == c.Topic && m.Queue == c.Queue && m.Exchange == c.Exchange }) {
						merged.Consume = append(merged.Consume, c)
					}
				}
				if merged.Env != nil {
					merged.Env = union(merged.Env, env)
					if env == nil {
						merged.Env = nil
					}
				}
			}
			result = append(result, flows...)
		}
	}
	slices.SortFunc(result, func(a, b Edge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Properties.Via, b.Properties.Via),
			cmp.Compare(a.Declared.Path, b.Declared.Path), cmp.Compare(a.Declared.Line, b.Declared.Line))
	})
	return result
}

// writerIndex finds, for a reader link, the writer links of the same server
// that may share a resource with it, so that Flows does not compare every
// reader with every writer. It may return writers that share nothing;
// sharedNames decides.
type writerIndex struct {
	byName   map[string][]int // "kind\x00lowercase name" to writer indexes
	patterns map[string][]int // literal prefix of a written key pattern to writer indexes
	keys     []writtenKey     // every written key, sorted
}

type writtenKey struct {
	key    string
	writer int
}

func newWriterIndex(writers []Edge) *writerIndex {
	x := &writerIndex{byName: map[string][]int{}, patterns: map[string][]int{}}
	add := func(kind, name string, i int) {
		k := kind + "\x00" + strings.ToLower(name)
		x.byName[k] = append(x.byName[k], i)
	}
	for i, writer := range writers {
		p := writer.Properties
		for _, topic := range p.Produce {
			add("topic", topic, i)
		}
		for _, entry := range p.Publish {
			if entry.Exchange != "" {
				add("exchange", entry.Exchange, i)
			} else {
				add("queue", entry.Queue, i)
			}
		}
		for _, table := range p.Tables {
			add("table", table, i)
			if _, name, qualified := strings.Cut(table, "."); qualified {
				add("table-name", name, i)
			}
		}
		for _, collection := range p.Collections {
			add("collection", collection, i)
		}
		for _, key := range p.Keys {
			add("key", key, i)
			if prefix, isPattern := literalPrefix(key); isPattern {
				x.patterns[prefix] = append(x.patterns[prefix], i)
			}
			x.keys = append(x.keys, writtenKey{key, i})
		}
	}
	slices.SortFunc(x.keys, func(a, b writtenKey) int { return strings.Compare(a.key, b.key) })
	return x
}

// candidates returns the indexes of writers that may share a resource with
// reader, sorted, without duplicates.
func (x *writerIndex) candidates(reader LinkProperties) []int {
	var result []int
	find := func(kind, name string) { result = append(result, x.byName[kind+"\x00"+strings.ToLower(name)]...) }
	for _, c := range reader.Consume {
		if c.Topic != "" {
			find("topic", c.Topic)
			continue
		}
		find("queue", c.Queue)
		if c.Exchange != "" {
			find("exchange", c.Exchange)
		}
	}
	for _, table := range reader.Tables {
		find("table", table)
		if _, name, qualified := strings.Cut(table, "."); qualified {
			find("table", name) // a writer's unqualified table
		} else {
			find("table-name", table) // a writer's qualified table
		}
	}
	for _, collection := range reader.Collections {
		find("collection", collection)
	}
	for _, key := range reader.Keys {
		find("key", key)
		// Written patterns whose literal prefix starts this key.
		for i := 0; i <= len(key); i++ {
			result = append(result, x.patterns[key[:i]]...)
		}
		// Written keys that start with the literal prefix of this pattern.
		if prefix, isPattern := literalPrefix(key); isPattern {
			from, _ := slices.BinarySearchFunc(x.keys, prefix, func(k writtenKey, p string) int { return strings.Compare(k.key, p) })
			for _, k := range x.keys[from:] {
				if !strings.HasPrefix(k.key, prefix) {
					break
				}
				result = append(result, k.writer)
			}
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// literalPrefix returns the part of a Redis key before its first wildcard,
// and whether it has one.
func literalPrefix(key string) (string, bool) {
	i := strings.IndexAny(key, "*?")
	if i < 0 {
		return key, false
	}
	return key[:i], true
}

// writes reports whether data flows from a writer edge to a reader edge of
// these types.
func writes(writerType, readerType string) bool {
	return writerType == "WRITES" && readerType == "READS" || writerType == "PUBLISHES" && readerType == "CONSUMES"
}

// sharedNames returns, in the reader's terms, the resources a writer link
// writes and a reader link reads, and whether there is any.
func sharedNames(writer, reader LinkProperties) (LinkProperties, bool) {
	var shared LinkProperties
	if writer.DB != nil && reader.DB != nil && *writer.DB != *reader.DB ||
		writer.Database != "" && reader.Database != "" && !strings.EqualFold(writer.Database, reader.Database) ||
		vhost(writer) != vhost(reader) {
		return shared, false
	}
	shared.Database, shared.DB = reader.Database, reader.DB
	matching := func(kind string, readerNames, writerNames []string) []string {
		var result []string
		for _, r := range readerNames {
			if slices.ContainsFunc(writerNames, func(w string) bool { return NameMatches(kind, w, r) }) {
				result = append(result, r)
			}
		}
		return result
	}
	shared.Tables = matching("table", reader.Tables, writer.Tables)
	shared.Collections = matching("collection", reader.Collections, writer.Collections)
	shared.Keys = matching("key", reader.Keys, writer.Keys)
	for _, c := range reader.Consume {
		if c.Topic != "" && slices.ContainsFunc(writer.Produce, func(p string) bool { return strings.EqualFold(p, c.Topic) }) ||
			c.Queue != "" && slices.ContainsFunc(writer.Publish, func(p Publish) bool { return delivers(p, c) }) {
			shared.Consume = append(shared.Consume, c)
		}
	}
	if len(shared.Consume) > 0 {
		shared.VHost = reader.VHost
	}
	return shared, len(shared.Tables)+len(shared.Collections)+len(shared.Keys)+len(shared.Consume) > 0
}

func vhost(p LinkProperties) string {
	if p.VHost == "" {
		return "/"
	}
	return p.VHost
}

// delivers reports whether a RabbitMQ publish entry reaches a consumed queue:
// directly through the default exchange, or through an exchange the queue is
// bound to, with a routing key its bindings match. Without routing keys on
// either side (a fanout exchange, or keys not declared), any message matches.
func delivers(p Publish, c Consumer) bool {
	if p.Exchange == "" {
		return strings.EqualFold(p.Queue, c.Queue)
	}
	if !strings.EqualFold(p.Exchange, c.Exchange) {
		return false
	}
	if len(p.RoutingKeys) == 0 || len(c.RoutingKeys) == 0 {
		return true
	}
	for _, published := range p.RoutingKeys {
		for _, binding := range c.RoutingKeys {
			if topicMatch(binding, published) || topicMatch(published, binding) {
				return true
			}
		}
	}
	return false
}

// topicMatch matches a RabbitMQ topic binding against a routing key: words
// are separated by dots, * is exactly one word, and # is zero or more words.
func topicMatch(pattern, key string) bool {
	var match func(p, k []string) bool
	match = func(p, k []string) bool {
		switch {
		case len(p) == 0:
			return len(k) == 0
		case p[0] == "#":
			for i := 0; i <= len(k); i++ {
				if match(p[1:], k[i:]) {
					return true
				}
			}
			return false
		case len(k) == 0:
			return false
		case p[0] == "*" || p[0] == k[0]:
			return match(p[1:], k[1:])
		}
		return false
	}
	return match(strings.Split(pattern, "."), strings.Split(key, "."))
}

// flowEnv returns the environments where both links apply, nil when that is
// every environment, and false when there is none.
func (w *Workspace) flowEnv(writer, reader Edge, envs []string) ([]string, bool) {
	if len(envs) == 0 {
		return nil, true
	}
	server := w.Entities[writer.To]
	var result []string
	for _, env := range envs {
		if EdgeApplies(w.Entities[writer.From], server, writer.Properties.Env, env) &&
			EdgeApplies(w.Entities[reader.From], server, reader.Properties.Env, env) {
			result = append(result, env)
		}
	}
	switch len(result) {
	case 0:
		return nil, false
	case len(envs):
		return nil, true
	}
	return result, true
}

// environmentNames lists every environment named in deployments or links,
// sorted.
func (w *Workspace) environmentNames() []string {
	var names []string
	for _, e := range w.Entities {
		for _, d := range e.Deploy {
			if d.Env != "" {
				names = append(names, d.Env)
			}
		}
		for _, link := range e.Links {
			names = append(names, link.Env...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func union(a, b []string) []string {
	result := slices.Clone(a)
	for _, s := range b {
		if !slices.Contains(result, s) {
			result = append(result, s)
		}
	}
	return result
}

// FlowNames lists the resources a DATA_FROM edge shares, as the reader names
// them: tables, collections, keys, topics, and queues.
func FlowNames(p LinkProperties) []string {
	names := slices.Concat(p.Tables, p.Collections, p.Keys)
	for _, c := range p.Consume {
		if c.Topic != "" {
			names = append(names, c.Topic)
		} else {
			names = append(names, "queue "+c.Queue)
		}
	}
	return names
}

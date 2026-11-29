// Package loom discovers, parses, and validates .loom files and builds the
// architecture graph they declare.
package loom

import (
	"fmt"
	"sort"
	"time"
)

// File is the content of one .loom or infra.loom file.
type File struct {
	Loom     int      `yaml:"loom"`
	Entities []Entity `yaml:"entities"`
}

// Entity is one declared app, web-app, or piece of infrastructure.
type Entity struct {
	Kind        string   `yaml:"kind" json:"kind"`
	ID          string   `yaml:"id" json:"id"`
	Name        string   `yaml:"name,omitempty" json:"name,omitempty"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	System      string   `yaml:"system,omitempty" json:"system,omitempty"`
	Owner       string   `yaml:"owner,omitempty" json:"owner,omitempty"`
	Tags        []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Language    string   `yaml:"language,omitempty" json:"language,omitempty"`
	URL         string   `yaml:"url,omitempty" json:"url,omitempty"`
	Framework   string   `yaml:"framework,omitempty" json:"framework,omitempty"`
	Mode        string   `yaml:"mode,omitempty" json:"mode,omitempty"`
	Deploy      []Deploy `yaml:"deploy,omitempty" json:"deploy,omitempty"`
	Links       []Link   `yaml:"links,omitempty" json:"links,omitempty"`

	// Dangling marks a placeholder for a link target that no file declares.
	// Its kind is inferred from the link type. It is never read from YAML.
	Dangling bool `yaml:"-" json:"dangling,omitempty"`
}

// Label is the display name, or the id when there is none.
func (e Entity) Label() string {
	if e.Name != "" {
		return e.Name
	}
	return e.ID
}

// Environments returns the environments the entity is deployed in, sorted.
// all is true when the entity has no deploy entries, or an entry without env:
// the entity then counts as present in every environment. A dangling
// placeholder has no deploy entries.
func (e Entity) Environments() (envs []string, all bool) {
	if len(e.Deploy) == 0 {
		return nil, true
	}
	seen := map[string]bool{}
	for _, deploy := range e.Deploy {
		if deploy.Env == "" {
			return nil, true
		}
		if !seen[deploy.Env] {
			seen[deploy.Env] = true
			envs = append(envs, deploy.Env)
		}
	}
	sort.Strings(envs)
	return envs, false
}

// InEnvironment reports whether the entity exists in env.
func (e Entity) InEnvironment(env string) bool {
	envs, all := e.Environments()
	return all || oneOf(env, envs...)
}

// EdgeApplies reports whether an edge exists in env. The link must apply there
// (its own env list, or else every environment of the source), and both ends
// must exist there.
func EdgeApplies(source, target Entity, linkEnv []string, env string) bool {
	if len(linkEnv) > 0 {
		if !oneOf(env, linkEnv...) {
			return false
		}
	} else if !source.InEnvironment(env) {
		return false
	}
	return target.InEnvironment(env)
}

// Deploy is one place where an entity runs.
type Deploy struct {
	Cluster   string `yaml:"cluster" json:"cluster"`
	Namespace string `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	Env       string `yaml:"env,omitempty" json:"env,omitempty"`
}

// Link is one declared interaction, written on the entity that starts it.
type Link struct {
	Type           string `yaml:"type" json:"type"`
	To             string `yaml:"to" json:"to"`
	LinkProperties `yaml:",inline"`
}

// LinkProperties are the details of a link: everything but its type and
// target. Each link type allows some of them (see linkTypes).
type LinkProperties struct {
	Endpoints   []string   `yaml:"endpoints,omitempty" json:"endpoints,omitempty"`
	Via         string     `yaml:"via,omitempty" json:"via,omitempty"`
	Access      string     `yaml:"access,omitempty" json:"access,omitempty"`
	DB          *int       `yaml:"db,omitempty" json:"db,omitempty"`
	Keys        []string   `yaml:"keys,omitempty" json:"keys,omitempty"`
	Database    string     `yaml:"database,omitempty" json:"database,omitempty"`
	Tables      []string   `yaml:"tables,omitempty" json:"tables,omitempty"`
	Collections []string   `yaml:"collections,omitempty" json:"collections,omitempty"`
	VHost       string     `yaml:"vhost,omitempty" json:"vhost,omitempty"`
	Produce     []string   `yaml:"produce,omitempty" json:"produce,omitempty"`
	Publish     []Publish  `yaml:"publish,omitempty" json:"publish,omitempty"`
	Consume     []Consumer `yaml:"consume,omitempty" json:"consume,omitempty"`
	Group       string     `yaml:"group,omitempty" json:"group,omitempty"`
	Env         []string   `yaml:"env,omitempty" json:"env,omitempty"` // empty: wherever the source runs
	Note        string     `yaml:"note,omitempty" json:"note,omitempty"`
}

// Publish is one RabbitMQ publish target: an exchange, with the routing keys
// used, or a queue reached through the default exchange.
type Publish struct {
	Exchange    string   `yaml:"exchange,omitempty" json:"exchange,omitempty"`
	Queue       string   `yaml:"queue,omitempty" json:"queue,omitempty"`
	RoutingKeys []string `yaml:"routing_keys,omitempty" json:"routing_keys,omitempty"`
}

// Consumer is one consume entry. On a kafka link it is a topic name, written
// as plain text. On a rabbitmq link it is a queue, with the exchange and
// routing keys it is bound to.
type Consumer struct {
	Topic       string   `yaml:"-" json:"-"`
	Queue       string   `yaml:"queue,omitempty" json:"queue,omitempty"`
	Exchange    string   `yaml:"exchange,omitempty" json:"exchange,omitempty"`
	RoutingKeys []string `yaml:"routing_keys,omitempty" json:"routing_keys,omitempty"`
}

// Workspace is the graph built from every file under one root.
type Workspace struct {
	Root     string
	Files    []SourceFile
	Entities map[string]Entity // by id, including dangling placeholders
	Sources  map[string]Source // where each declared entity is declared, by id
	Edges    []Edge
}

// SourceFile records a scanned file as it was when it was read.
type SourceFile struct {
	Path    string
	Size    int64
	ModTime time.Time
}

// Source is a position in a .loom file.
type Source struct {
	Path string
	Line int
}

func (s Source) String() string {
	if s.Line > 0 {
		return fmt.Sprintf("%s:%d", s.Path, s.Line)
	}
	return s.Path
}

// Edge is a directed relationship between two entities, created from a link.
// It always points from the entity that starts the connection to its target.
type Edge struct {
	From       string         // entity id of the initiator
	Type       string         // HTTP, READS, WRITES, PUBLISHES, or CONSUMES
	To         string         // entity id of the target
	Declared   Source         // the link that created this edge
	Properties LinkProperties // of the link, limited to what concerns this edge
}

// Problem is a validation error or warning. Errors make a workspace invalid;
// warnings do not.
type Problem struct {
	Path       string
	Line       int
	Code       Code
	EntityKind string // set when the problem is about one entity with a known kind
	EntityID   string // set when the problem is about one entity
	Message    string
	Warning    bool
}

// Text is the message, prefixed with the entity it is about, such as
// `app "svc": invalid access "banana"`.
func (p Problem) Text() string {
	switch {
	case p.EntityKind != "":
		return fmt.Sprintf("%s %q: %s", p.EntityKind, p.EntityID, p.Message)
	case p.EntityID != "":
		return fmt.Sprintf("entity %q: %s", p.EntityID, p.Message)
	}
	return p.Message
}

func (p Problem) String() string {
	location := Source{Path: p.Path, Line: p.Line}.String()
	if location == "" {
		return p.Text()
	}
	return location + ": " + p.Text()
}

// Dangling returns the number of placeholder entities.
func (w *Workspace) Dangling() int {
	count := 0
	for _, entity := range w.Entities {
		if entity.Dangling {
			count++
		}
	}
	return count
}

// CountErrors returns the number of problems that are errors, not warnings.
func CountErrors(problems []Problem) int {
	count := 0
	for _, problem := range problems {
		if !problem.Warning {
			count++
		}
	}
	return count
}

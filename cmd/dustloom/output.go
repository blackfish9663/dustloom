package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"text/tabwriter"

	"github.com/blackfish9663/dustloom/internal/graph"
	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/store"
)

// version is set at release time with -ldflags "-X main.version=v1.2.3".
var version string

// buildVersion returns the release version, the module version for
// "go install …@version", or "dev", plus the VCS revision when known.
func buildVersion() string {
	v := version
	info, ok := debug.ReadBuildInfo()
	if v == "" && ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		v = info.Main.Version
	}
	if v == "" {
		v = "dev"
	}
	if ok {
		var revision, dirty string
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				if setting.Value == "true" {
					dirty = "-dirty"
				}
			}
		}
		if len(revision) > 12 {
			revision = revision[:12]
		}
		if revision != "" {
			v += " (" + revision + dirty + ")"
		}
	}
	return v
}

func (c cli) json(value any) {
	encoder := json.NewEncoder(c.stdout)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

// jsonSource is a position in a .loom file.
type jsonSource struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
}

func sourceOf(source loom.Source) *jsonSource {
	if source.Path == "" {
		return nil
	}
	return &jsonSource{File: source.Path, Line: source.Line}
}

type jsonProblem struct {
	Severity   string `json:"severity"`
	Code       string `json:"code"`
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	EntityKind string `json:"entity_kind,omitempty"`
	Entity     string `json:"entity,omitempty"`
	Message    string `json:"message"`
}

func severity(problem loom.Problem, strict bool) string {
	if problem.Warning && !strict {
		return "warning"
	}
	return "error"
}

// printProblems prints problems to stderr as text, or to stdout as GitHub
// Actions annotations. JSON output includes them in the result instead.
func (c cli) printProblems(problems []loom.Problem, strict bool) {
	for _, problem := range problems {
		level := severity(problem, strict)
		switch c.format {
		case "json":
		case "github":
			properties := "title=" + escapeProperty("dustloom "+string(problem.Code))
			if problem.Path != "" {
				properties = "file=" + escapeProperty(relative(problem.Path)) + "," + properties
				if problem.Line > 0 {
					properties = strings.Replace(properties, ",title=", fmt.Sprintf(",line=%d,title=", problem.Line), 1)
				}
			}
			fmt.Fprintf(c.stdout, "::%s %s::%s\n", level, properties, escapeData(problem.Text()))
		default:
			fmt.Fprintf(c.stderr, "%s: %s [%s]\n", strings.ToUpper(level), problem, problem.Code)
		}
	}
}

// relative returns path relative to the working directory when it is inside
// it. GitHub Actions runs in the repository root and expects annotation paths
// relative to it.
func relative(path string) string {
	dir, err := os.Getwd()
	if err != nil {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return filepath.ToSlash(rel)
}

// escapeData and escapeProperty follow the GitHub Actions workflow command
// format.
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

// summary describes a workspace, such as "6 entities (1 dangling) and 6 edges".
func summary(workspace *loom.Workspace) string {
	entities := fmt.Sprintf("%d entities", len(workspace.Entities))
	if dangling := workspace.Dangling(); dangling > 0 {
		entities += fmt.Sprintf(" (%d dangling)", dangling)
	}
	return fmt.Sprintf("%s and %d edges", entities, len(workspace.Edges))
}

// printValidation reports the result of check or index. indexPath is set when
// index wrote the graph.
func (c cli) printValidation(command string, workspace *loom.Workspace, problems []loom.Problem, strict bool, errors int, indexPath string) {
	if c.format == "json" {
		result := struct {
			OK       bool          `json:"ok"`
			Root     string        `json:"root"`
			Index    string        `json:"index,omitempty"`
			Entities int           `json:"entities"`
			Dangling int           `json:"dangling"`
			Edges    int           `json:"edges"`
			Errors   int           `json:"errors"`
			Warnings int           `json:"warnings"`
			Problems []jsonProblem `json:"problems"`
		}{OK: errors == 0, Root: workspace.Root, Index: indexPath, Entities: len(workspace.Entities),
			Dangling: workspace.Dangling(), Edges: len(workspace.Edges), Errors: errors,
			Warnings: len(problems) - errors, Problems: []jsonProblem{}}
		for _, problem := range problems {
			result.Problems = append(result.Problems, jsonProblem{
				Severity: severity(problem, strict), Code: string(problem.Code), File: problem.Path, Line: problem.Line,
				EntityKind: problem.EntityKind, Entity: problem.EntityID, Message: problem.Message,
			})
		}
		c.json(result)
		return
	}
	c.printProblems(problems, strict)
	switch {
	case errors > 0 && command == "index":
		fmt.Fprintf(c.stderr, "Found %d error(s); the graph was not updated\n", errors)
	case errors > 0:
		fmt.Fprintf(c.stderr, "Found %d error(s)\n", errors)
	case indexPath != "":
		fmt.Fprintf(c.stdout, "Indexed %s into %s\n", summary(workspace), indexPath)
	default:
		fmt.Fprintf(c.stdout, "OK: %s under %s\n", summary(workspace), workspace.Root)
	}
}

// jsonNode is an entity with its declared fields, plus where it is declared.
type jsonNode struct {
	loom.Entity
	Source *jsonSource `json:"source,omitempty"`
}

func nodeJSON(node store.Node) jsonNode {
	return jsonNode{Entity: node.Entity, Source: sourceOf(node.Source)}
}

func (c cli) printList(nodes []store.Node) {
	if c.format == "json" {
		result := []jsonNode{}
		for _, node := range nodes {
			result = append(result, nodeJSON(node))
		}
		c.json(result)
		return
	}
	for _, node := range nodes {
		entity := node.Entity
		detail := node.Key()
		if entity.System != "" {
			detail += " system=" + entity.System
		}
		if entity.Description != "" {
			detail += " - " + entity.Description
		}
		if entity.Dangling {
			detail += " (dangling: not declared in any file)"
		} else {
			detail += " (" + node.Source.String() + ")"
		}
		fmt.Fprintln(c.stdout, entity.Label()+"\t"+detail)
	}
}

func (c cli) printShow(node store.Node) {
	if c.format == "json" {
		c.json(nodeJSON(node))
		return
	}
	entity := node.Entity
	lines := []string{node.Key()}
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, label+": "+value)
		}
	}
	add("name", entity.Name)
	add("description", entity.Description)
	add("system", entity.System)
	add("owner", entity.Owner)
	add("tags", strings.Join(entity.Tags, ", "))
	add("language", entity.Language)
	add("url", entity.URL)
	add("framework", entity.Framework)
	add("mode", entity.Mode)
	if envs, all := entity.Environments(); !all {
		add("environments", strings.Join(envs, ", "))
	}
	if len(entity.Deploy) > 0 {
		lines = append(lines, "deploy:")
		for _, d := range entity.Deploy {
			place := d.Cluster
			if d.Namespace != "" {
				place += "/" + d.Namespace
			}
			if d.Env != "" {
				place += " (" + d.Env + ")"
			}
			lines = append(lines, "  "+place)
		}
	}
	if entity.Dangling {
		add("dangling", "not declared in any file; links point here")
	} else {
		add("source", node.Source.String())
	}
	if len(entity.Links) > 0 {
		lines = append(lines, "links:")
		for _, link := range entity.Links {
			lines = append(lines, "  "+linkSummary(link))
		}
	}
	fmt.Fprintln(c.stdout, strings.Join(lines, "\n"))
}

// linkSummary describes a link on one line, such as
// "kafka -> kafka-events: produce orders.placed; via KAFKA_BROKERS".
func linkSummary(link loom.Link) string {
	p := link.LinkProperties
	var parts []string
	add := func(label string, values ...string) {
		if len(values) > 0 && values[0] != "" {
			parts = append(parts, strings.TrimSpace(label+" "+strings.Join(values, ", ")))
		}
	}
	add("", p.Endpoints...)
	add("access", p.Access)
	if p.DB != nil {
		add("db", fmt.Sprint(*p.DB))
	}
	add("keys", p.Keys...)
	add("database", p.Database)
	add("tables", p.Tables...)
	add("collections", p.Collections...)
	add("vhost", p.VHost)
	add("produce", p.Produce...)
	for _, entry := range p.Publish {
		if entry.Exchange != "" {
			keys := ""
			if len(entry.RoutingKeys) > 0 {
				keys = " (" + strings.Join(entry.RoutingKeys, ", ") + ")"
			}
			add("publish to exchange", entry.Exchange+keys)
		} else {
			add("publish to queue", entry.Queue)
		}
	}
	var topics []string
	for _, entry := range p.Consume {
		if entry.Topic != "" {
			topics = append(topics, entry.Topic)
			continue
		}
		binding := ""
		if entry.Exchange != "" {
			binding = " (bound to exchange " + entry.Exchange
			if len(entry.RoutingKeys) > 0 {
				binding += ": " + strings.Join(entry.RoutingKeys, ", ")
			}
			binding += ")"
		}
		add("consume queue", entry.Queue+binding)
	}
	add("consume", topics...)
	add("group", p.Group)
	add("env", p.Env...)
	add("via", p.Via)
	add("note", p.Note)
	summary := link.Type + " -> " + link.To
	if len(parts) > 0 {
		summary += ": " + strings.Join(parts, "; ")
	}
	return summary
}

func (c cli) printUsage(uses []graph.Use, name, on string) {
	if c.format == "json" {
		type jsonUse struct {
			Resource string      `json:"resource"`
			Name     string      `json:"name"`
			On       string      `json:"on"`
			Role     string      `json:"role"`
			By       string      `json:"by"`
			Detail   string      `json:"detail,omitempty"`
			Source   *jsonSource `json:"source,omitempty"`
		}
		result := []jsonUse{}
		for _, use := range uses {
			result = append(result, jsonUse{Resource: use.Kind, Name: use.Name, On: key(use.On), Role: use.Role,
				By: key(use.By), Detail: use.Detail, Source: sourceOf(use.Declared)})
		}
		c.json(result)
		return
	}
	if len(uses) == 0 {
		switch {
		case name == "":
			fmt.Fprintf(c.stdout, "No links name anything on %s\n", on)
		case on != "":
			fmt.Fprintf(c.stdout, "No links use %q on %s\n", name, on)
		default:
			fmt.Fprintf(c.stdout, "No links use %q\n", name)
		}
		return
	}
	w := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	group := ""
	for _, use := range uses {
		if heading := fmt.Sprintf("%s %s on %s", use.Kind, use.Name, key(use.On)); heading != group {
			if group != "" {
				fmt.Fprintln(w)
			}
			fmt.Fprintln(w, heading)
			group = heading
		}
		declared := use.Declared
		declared.Path = relative(declared.Path)
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", use.Role, key(use.By), use.Detail, declared)
	}
	w.Flush()
}

func key(e loom.Entity) string { return e.Kind + ":" + e.ID }

func label(e loom.Entity) string {
	if e.Dangling {
		return "dangling"
	}
	return e.Label()
}

func (c cli) printTrace(start store.Node, steps []store.Step, depth int, env string, up bool) {
	direction := "down"
	if up {
		direction = "up"
	}
	if c.format == "json" {
		type jsonStep struct {
			Depth    int                 `json:"depth"`
			From     string              `json:"from"`
			Type     string              `json:"type"`
			To       string              `json:"to"`
			Dangling bool                `json:"dangling,omitempty"`
			Link     loom.LinkProperties `json:"link"`
			Source   *jsonSource         `json:"source,omitempty"`
		}
		result := struct {
			Start     string     `json:"start"`
			Direction string     `json:"direction"`
			Depth     int        `json:"depth"`
			Env       string     `json:"env,omitempty"`
			Edges     []jsonStep `json:"edges"`
		}{Start: start.Key(), Direction: direction, Depth: depth, Env: env, Edges: []jsonStep{}}
		for _, step := range steps {
			result.Edges = append(result.Edges, jsonStep{
				Depth: step.Depth, From: key(step.From), Type: step.Type, To: key(step.To),
				Dangling: step.From.Dangling || step.To.Dangling, Link: step.Link, Source: sourceOf(step.Declared),
			})
		}
		c.json(result)
		return
	}
	if len(steps) == 0 {
		if up {
			fmt.Fprintf(c.stdout, "No incoming edges to %s\n", start.Key())
		} else {
			fmt.Fprintf(c.stdout, "No outgoing edges from %s\n", start.Key())
		}
		return
	}
	for _, step := range steps {
		flow := ""
		if step.Type == loom.DataFrom {
			flow = fmt.Sprintf(" via %s: %s", step.Link.Via, strings.Join(loom.FlowNames(step.Link), ", "))
		}
		if up {
			fmt.Fprintf(c.stdout, "%s <--%s-- %s (%s)%s\n", step.To.ID, step.Type, key(step.From), label(step.From), flow)
		} else {
			fmt.Fprintf(c.stdout, "%s --%s--> %s (%s)%s\n", step.From.ID, step.Type, key(step.To), label(step.To), flow)
		}
	}
}

func (c cli) printDiff(diff loom.Diff) {
	if c.format == "json" {
		c.json(diff)
		return
	}
	if diff.Empty() {
		fmt.Fprintln(c.stdout, "No changes since the last index")
		return
	}
	marks := map[string]string{loom.Added: "+", loom.Removed: "-", loom.Changed: "~"}
	fields := func(names []string) string {
		if len(names) == 0 {
			return ""
		}
		return ": " + strings.Join(names, ", ")
	}
	for _, change := range diff.Entities {
		fmt.Fprintf(c.stdout, "%s %s:%s%s\n", marks[change.Change], change.Kind, change.ID, fields(change.Fields))
	}
	for _, change := range diff.Edges {
		fmt.Fprintf(c.stdout, "%s %s --%s--> %s%s\n", marks[change.Change], change.From, change.Type, change.To, fields(change.Fields))
	}
}

func (c cli) printVersion(dustloom string, indexSchema int) {
	if c.format == "json" {
		c.json(struct {
			Dustloom    string `json:"dustloom"`
			Format      int    `json:"format"`
			IndexSchema int    `json:"index_schema"`
			Go          string `json:"go"`
		}{dustloom, 1, indexSchema, runtime.Version()})
		return
	}
	fmt.Fprintf(c.stdout, "dustloom %s\nformat: loom 1\nindex schema: %d\ngo: %s\n", dustloom, indexSchema, runtime.Version())
}

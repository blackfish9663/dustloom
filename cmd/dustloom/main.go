// Command dustloom validates .loom architecture files, indexes them into a
// local graph, and queries that graph.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/blackfish9663/dustloom/internal/graph"
	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/mcpserver"
	"github.com/blackfish9663/dustloom/internal/store"
	"github.com/blackfish9663/dustloom/internal/ui"
	"github.com/blackfish9663/dustloom/web"
)

const usage = `Dustloom: index .loom architecture files and query the graph.

Usage:
  dustloom check [root]               Validate files; exit 1 on errors
  dustloom index [root]               Validate, then write <root>/.dustloom/graph.db
  dustloom list  [root]               List indexed entities
  dustloom show  [root] <kind> <id>   Show one indexed entity
  dustloom trace [root] <id> [depth]  Follow edges from an entity (default depth 3)
  dustloom usage [root] <name>        Who uses a topic, queue, exchange, table, key, or endpoint
  dustloom diff  [root]               Show what changed in the files since the last index
  dustloom version                    Show the Dustloom, format, and index versions
  dustloom mcp   [root]               Serve the indexed graph to coding agents (MCP over stdio)
  dustloom ui    [root]               Explore the indexed graph in the browser (3D)

root defaults to the current directory. list, show, trace, and usage read the
graph written by index; run index again after editing .loom files.

Options:
  --up             trace: follow incoming edges instead (who depends on the entity)
  --env <name>     list, trace, usage: only entities and links that exist in this environment
  --on <id>        usage: only names on this entity; without a name, list all of them
  --strict         check, index: treat warnings (such as dangling links) as errors
  --format <name>  text (default) or json; check and index also accept github
                   (GitHub Actions annotations)
  --port <n>       ui: port on 127.0.0.1 (default 7749; 0 picks a free one)
  -h, --help       Show this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type cli struct {
	stdout, stderr io.Writer
	format         string
}

type options struct {
	env    string
	on     string
	strict bool
	up     bool
	format string
	port   string
}

// optionCommands lists the commands that accept each option.
var optionCommands = map[string][]string{
	"--env":           {"list", "trace", "usage"},
	"--on":            {"usage"},
	"--strict":        {"check", "index"},
	"--up":            {"trace"},
	"--port":          {"ui"},
	"--format json":   {"check", "index", "list", "show", "trace", "usage", "diff", "version"},
	"--format github": {"check", "index"},
}

func run(args []string, stdout, stderr io.Writer) int {
	c := cli{stdout: stdout, stderr: stderr, format: "text"}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 1
	}
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			fmt.Fprint(stdout, usage)
			return 0
		}
		if arg == "--version" {
			args = []string{"version"}
		}
	}

	command := args[0]
	switch command {
	case "help", "check", "index", "list", "show", "trace", "usage", "diff", "version", "mcp", "ui":
	default:
		return c.fail("unknown command %q (run 'dustloom --help')", command)
	}
	rest, opts, err := parseOptions(args[1:])
	if err != nil {
		return c.fail("%v", err)
	}
	used := map[string]bool{"--env": opts.env != "", "--on": opts.on != "", "--strict": opts.strict, "--up": opts.up, "--port": opts.port != "",
		"--format " + opts.format: opts.format != "" && opts.format != "text"}
	for option, commands := range optionCommands {
		if used[option] && !slices.Contains(commands, command) {
			return c.fail("%s is only supported by %s", option, joinAnd(commands))
		}
	}
	if opts.format != "" {
		c.format = opts.format
	}

	switch command {
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		if len(rest) > 0 {
			return c.fail("usage: dustloom version")
		}
		return c.version()
	case "check", "index", "list", "diff", "mcp", "ui":
		if len(rest) > 1 {
			return c.fail("usage: dustloom %s [root]", command)
		}
		root := "."
		if len(rest) == 1 {
			root = rest[0]
		}
		switch command {
		case "check":
			return c.check(root, opts.strict)
		case "index":
			return c.index(root, opts.strict)
		case "diff":
			return c.diff(root)
		case "mcp":
			return c.mcp(root)
		case "ui":
			return c.ui(root, opts.port)
		default:
			return c.list(root, opts.env)
		}
	case "show":
		switch len(rest) {
		case 2:
			return c.show(".", rest[0], rest[1])
		case 3:
			return c.show(rest[0], rest[1], rest[2])
		}
		return c.fail("usage: dustloom show [root] <kind> <id>")
	case "trace":
		root, id, depthArg := ".", "", ""
		switch len(rest) {
		case 1:
			id = rest[0]
		case 2:
			// "trace <id> <depth>" when the second argument is a number, otherwise "trace <root> <id>".
			if _, err := strconv.Atoi(rest[1]); err == nil {
				id, depthArg = rest[0], rest[1]
			} else {
				root, id = rest[0], rest[1]
			}
		case 3:
			root, id, depthArg = rest[0], rest[1], rest[2]
		default:
			return c.fail("usage: dustloom trace [root] <id> [depth]")
		}
		depth := 3
		if depthArg != "" {
			n, err := strconv.Atoi(depthArg)
			if err != nil || n < 1 {
				return c.fail("invalid depth %q: use a whole number of 1 or more", depthArg)
			}
			depth = n
		}
		return c.trace(root, id, depth, opts.env, opts.up)
	case "usage":
		root, name := ".", ""
		switch len(rest) {
		case 0:
		case 1:
			// A lone argument is the name, unless it is an indexed root.
			if _, err := os.Stat(store.Path(rest[0])); err == nil {
				root = rest[0]
			} else {
				name = rest[0]
			}
		case 2:
			root, name = rest[0], rest[1]
		default:
			return c.fail("usage: dustloom usage [root] <name> [--on <id>]")
		}
		if name == "" && opts.on == "" {
			return c.fail("usage: dustloom usage [root] <name> [--on <id>]")
		}
		return c.usage(root, name, opts.on, opts.env)
	}
	return c.fail("unknown command %q (run 'dustloom --help')", command)
}

// parseOptions separates options from positional arguments and rejects unknown options.
func parseOptions(args []string) (positional []string, opts options, err error) {
	// value reads the value of --name, given as "--name value" or "--name=value".
	value := func(i *int, name, example string) (string, error) {
		arg := args[*i]
		missing := fmt.Errorf("%s needs a value, for example %s %s", name, name, example)
		if v, ok := strings.CutPrefix(arg, name+"="); ok {
			if v == "" {
				return "", missing
			}
			return v, nil
		}
		if *i+1 >= len(args) || args[*i+1] == "" || strings.HasPrefix(args[*i+1], "-") {
			return "", missing
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--env" || strings.HasPrefix(arg, "--env="):
			if opts.env, err = value(&i, "--env", "prod"); err != nil {
				return nil, opts, err
			}
		case arg == "--on" || strings.HasPrefix(arg, "--on="):
			if opts.on, err = value(&i, "--on", "kafka-events"); err != nil {
				return nil, opts, err
			}
		case arg == "--format" || strings.HasPrefix(arg, "--format="):
			if opts.format, err = value(&i, "--format", "json"); err != nil {
				return nil, opts, err
			}
			if !slices.Contains([]string{"text", "json", "github"}, opts.format) {
				return nil, opts, fmt.Errorf("unknown format %q: use text, json, or github", opts.format)
			}
		case arg == "--port" || strings.HasPrefix(arg, "--port="):
			if opts.port, err = value(&i, "--port", "7749"); err != nil {
				return nil, opts, err
			}
			if n, err := strconv.Atoi(opts.port); err != nil || n < 0 || n > 65535 {
				return nil, opts, fmt.Errorf("invalid port %q: use a number from 0 to 65535", opts.port)
			}
		case arg == "--strict":
			opts.strict = true
		case arg == "--up":
			opts.up = true
		case strings.HasPrefix(arg, "-"):
			return nil, opts, fmt.Errorf("unknown option %q (run 'dustloom --help')", arg)
		default:
			positional = append(positional, arg)
		}
	}
	return positional, opts, nil
}

func (c cli) fail(format string, args ...any) int {
	fmt.Fprintf(c.stderr, "ERROR: "+format+"\n", args...)
	return 1
}

func (c cli) validate(rootArg string, strict bool) (*loom.Workspace, []loom.Problem, int, bool) {
	root, err := loom.ResolveRoot(rootArg)
	if err != nil {
		c.fail("%v", err)
		return nil, nil, 0, false
	}
	workspace, problems := loom.IndexRoot(root)
	return workspace, problems, countErrors(problems, strict), true
}

func (c cli) check(rootArg string, strict bool) int {
	workspace, problems, errors, ok := c.validate(rootArg, strict)
	if !ok {
		return 1
	}
	c.printValidation("check", workspace, problems, strict, errors, "")
	if errors > 0 {
		return 1
	}
	return 0
}

func (c cli) index(rootArg string, strict bool) int {
	workspace, problems, errors, ok := c.validate(rootArg, strict)
	if !ok {
		return 1
	}
	if errors > 0 {
		c.printValidation("index", workspace, problems, strict, errors, "")
		return 1
	}
	path := store.Path(workspace.Root)
	db, err := store.Create(path)
	if err != nil {
		return c.fail("%v", err)
	}
	defer db.Close()
	if err := db.Replace(workspace); err != nil {
		return c.fail("%v", err)
	}
	c.printValidation("index", workspace, problems, strict, 0, path)
	return 0
}

// open opens the index of a root for reading and warns when it is out of date.
func (c cli) open(rootArg string, warnStale bool) (*store.Store, string, bool) {
	root, err := loom.ResolveRoot(rootArg)
	if err != nil {
		c.fail("%v", err)
		return nil, "", false
	}
	db, err := store.OpenReadOnly(store.Path(root))
	if err != nil {
		c.fail("%v", err)
		return nil, "", false
	}
	if !warnStale {
		return db, root, true
	}
	changed, err := db.Stale()
	if err != nil {
		db.Close()
		c.fail("%v", err)
		return nil, "", false
	}
	if len(changed) > 0 {
		fmt.Fprintf(c.stderr, "WARNING: the index is out of date; run 'dustloom index %s'. Changed since the last index:\n", rootArg)
		for _, path := range changed {
			fmt.Fprintf(c.stderr, "  - %s\n", path)
		}
	}
	return db, root, true
}

func (c cli) list(root, env string) int {
	db, _, ok := c.open(root, true)
	if !ok {
		return 1
	}
	defer db.Close()
	nodes, err := db.List(env)
	if err != nil {
		return c.fail("%v", err)
	}
	c.printList(nodes)
	return 0
}

func (c cli) show(root, kind, id string) int {
	db, _, ok := c.open(root, true)
	if !ok {
		return 1
	}
	defer db.Close()
	node, err := db.Get(kind, id)
	if err != nil {
		return c.fail("%v", err)
	}
	c.printShow(node)
	return 0
}

func (c cli) trace(root, id string, depth int, env string, up bool) int {
	db, _, ok := c.open(root, true)
	if !ok {
		return 1
	}
	defer db.Close()
	start, steps, err := db.Trace(id, depth, env, up)
	if err != nil {
		return c.fail("%v", err)
	}
	c.printTrace(start, steps, depth, env, up)
	return 0
}

func (c cli) usage(root, name, on, env string) int {
	db, _, ok := c.open(root, true)
	if !ok {
		return 1
	}
	defer db.Close()
	workspace, err := db.Workspace()
	if err != nil {
		return c.fail("%v", err)
	}
	g := graph.New(workspace)
	if on != "" {
		if _, ok := g.Entity(on); !ok {
			return c.fail("entity %q not found", on)
		}
	}
	c.printUsage(g.Usage(name, on, env), name, on)
	return 0
}

func (c cli) diff(rootArg string) int {
	workspace, problems, errors, ok := c.validate(rootArg, false)
	if !ok {
		return 1
	}
	if errors > 0 {
		c.printProblems(problems, false)
		fmt.Fprintf(c.stderr, "Found %d error(s); fix them to compare with the index\n", errors)
		return 1
	}
	db, _, ok := c.open(workspace.Root, false)
	if !ok {
		return 1
	}
	defer db.Close()
	indexed, err := db.Workspace()
	if err != nil {
		return c.fail("%v", err)
	}
	c.printProblems(problems, false)
	c.printDiff(loom.Compare(indexed, workspace))
	return 0
}

// mcp serves the graph of root over stdio until the client disconnects. The
// index does not have to exist yet: tools report how to create it.
func (c cli) mcp(rootArg string) int {
	root, err := loom.ResolveRoot(rootArg)
	if err != nil {
		return c.fail("%v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := mcpserver.New(root, buildVersion()).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return c.fail("%v", err)
	}
	return 0
}

// ui serves the graph explorer on 127.0.0.1 until interrupted.
func (c cli) ui(rootArg, port string) int {
	root, err := loom.ResolveRoot(rootArg)
	if err != nil {
		return c.fail("%v", err)
	}
	if port == "" {
		port = "7749"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return c.fail("%v (choose another port with --port)", err)
	}
	if _, err := os.Stat(store.Path(root)); err != nil {
		fmt.Fprintf(c.stderr, "WARNING: no index yet; run 'dustloom index %s', then reload the page\n", rootArg)
	}
	server := &http.Server{Handler: ui.Handler(root, buildVersion(), web.Assets())}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	fmt.Fprintf(c.stdout, "Dustloom UI for %s: http://%s/ (Ctrl+C to stop)\n", root, listener.Addr())
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return c.fail("%v", err)
	}
	return 0
}

func (c cli) version() int {
	c.printVersion(buildVersion(), store.SchemaVersion)
	return 0
}

// countErrors returns the number of errors; with strict, warnings count too.
func countErrors(problems []loom.Problem, strict bool) int {
	if strict {
		return len(problems)
	}
	return loom.CountErrors(problems)
}

// joinAnd joins words as "a, b, and c" ("a and b" for two).
func joinAnd(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	case 2:
		return words[0] + " and " + words[1]
	}
	return strings.Join(words[:len(words)-1], ", ") + ", and " + words[len(words)-1]
}

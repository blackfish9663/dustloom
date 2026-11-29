package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// copyExamples copies the example workspace, without any index, to a temporary directory.
func copyExamples(t *testing.T) string {
	t.Helper()
	source := filepath.Join("..", "..", "examples", "Projects")
	target := t.TempDir()
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".dustloom" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(target, relative), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(target, relative), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(previous) })
}

func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s exists, want it not created", path)
	}
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := runCLI(args...)
	if code != 0 {
		t.Fatalf("dustloom %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, stdout, stderr)
	}
	return stdout
}

func TestReadCommandsDefaultToCurrentDirectory(t *testing.T) {
	workspace := copyExamples(t)
	chdir(t, workspace)
	mustRun(t, "index")

	if out := mustRun(t, "trace", "api-gateway"); !strings.Contains(out, "api-gateway --HTTP--> app:orders") {
		t.Errorf("trace api-gateway = %q", out)
	}
	if out := mustRun(t, "trace", "api-gateway", "1"); strings.Count(out, "\n") != 13 {
		t.Errorf("trace api-gateway 1 = %q, want its twelve direct edges and its data from identity", out)
	}
	if out := mustRun(t, "show", "app", "orders"); !strings.Contains(out, "name: Orders\n") || !strings.Contains(out, "language: java") {
		t.Errorf("show app orders = %q", out)
	}
	if out := mustRun(t, "trace", "eta", "1"); out != "eta --READS--> mongodb:events-lake (Event lake)\n"+
		"eta --READS--> redis:redis-geo (Live courier positions)\n"+
		"eta --DATA_FROM--> app:tracking (Tracking) via redis-geo: courier:loc:*\n" {
		t.Errorf("trace eta = %q", out)
	}
	if out := mustRun(t, "trace", "redis-geo"); out != "No outgoing edges from redis:redis-geo\n" {
		t.Errorf("trace redis-geo = %q", out)
	}
	assertMissing(t, filepath.Join(workspace, "edge-gateway", ".dustloom"))
	assertMissing(t, filepath.Join(workspace, "app"))
}

func TestExplicitRoot(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	if out := mustRun(t, "trace", workspace, "customer-web"); strings.Count(out, "\n") != 51 {
		t.Errorf("trace = %q, want 51 edges", out)
	}
	if out := mustRun(t, "trace", workspace, "customer-web", "1"); out != "customer-web --HTTP--> app:api-gateway (API gateway)\n" {
		t.Errorf("trace depth 1 = %q, want one edge", out)
	}
	if out := mustRun(t, "show", workspace, "web-app", "customer-web"); !strings.Contains(out, "framework: next") {
		t.Errorf("show = %q", out)
	}
	if out := mustRun(t, "list", workspace); strings.Count(out, "\n") != 36 {
		t.Errorf("list = %q, want 36 entities", out)
	}
}

func TestIndexRefusesInvalidWorkspace(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	bad := filepath.Join(workspace, "bad", ".loom")
	if err := os.MkdirAll(filepath.Dir(bad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("loom: 1\nentities:\n  - kind: app\n    id: bad-app\n    links:\n      - type: http\n        to: redis-cache\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runCLI("index", workspace)
	if code != 1 || !strings.Contains(stderr, "the graph was not updated") || !strings.Contains(stderr, ".loom:6: app \"bad-app\": HTTP link must target an app") {
		t.Errorf("index: exit %d, stderr %q", code, stderr)
	}
	if out := mustRun(t, "list", workspace); strings.Contains(out, "bad-app") {
		t.Errorf("invalid entity was published: %q", out)
	}
}

func TestDanglingLinksAndStrict(t *testing.T) {
	workspace := copyExamples(t)
	ghost := filepath.Join(workspace, "svc", ".loom")
	if err := os.MkdirAll(filepath.Dir(ghost), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ghost, []byte("loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI("check", workspace)
	if code != 0 || !strings.HasPrefix(stdout, "OK: 38 entities (1 dangling) and 96 edges under ") ||
		!strings.Contains(stderr, "WARNING: ") || !strings.Contains(stderr, `links to dangling id "ghost"`) {
		t.Errorf("check: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, _, stderr = runCLI("check", "--strict", workspace)
	if code != 1 || !strings.Contains(stderr, "ERROR: ") || !strings.Contains(stderr, "Found 1 error(s)") {
		t.Errorf("check --strict: exit %d, stderr %q", code, stderr)
	}
	code, _, _ = runCLI("index", workspace, "--strict")
	if code != 1 {
		t.Errorf("index --strict: exit %d, want 1", code)
	}
	assertMissing(t, filepath.Join(workspace, ".dustloom"))

	if out := mustRun(t, "index", workspace); !strings.HasPrefix(out, "Indexed 38 entities (1 dangling) and 96 edges into ") {
		t.Errorf("index = %q", out)
	}
	if out := mustRun(t, "trace", workspace, "svc"); out != "svc --HTTP--> app:ghost (dangling)\n" {
		t.Errorf("trace = %q", out)
	}
	if code, _, stderr := runCLI("list", "--strict", workspace); code != 1 || !strings.Contains(stderr, "--strict is only supported by check and index") {
		t.Errorf("list --strict: exit %d, stderr %q", code, stderr)
	}
}

func TestCheck(t *testing.T) {
	workspace := copyExamples(t)
	if out := mustRun(t, "check", workspace); !strings.HasPrefix(out, "OK: 36 entities and 95 edges under ") {
		t.Errorf("check = %q", out)
	}
	assertMissing(t, filepath.Join(workspace, ".dustloom"))

	code, _, stderr := runCLI("check", t.TempDir())
	if code != 1 || !strings.Contains(stderr, "no .loom or infra.loom files found") {
		t.Errorf("check of an empty directory: exit %d, stderr %q", code, stderr)
	}
}

func TestReadCommandsRequireAnIndex(t *testing.T) {
	workspace := copyExamples(t)
	code, _, stderr := runCLI("list", workspace)
	if code != 1 || !strings.Contains(stderr, "run 'dustloom index' first") {
		t.Errorf("list without index: exit %d, stderr %q", code, stderr)
	}
	assertMissing(t, filepath.Join(workspace, ".dustloom"))
}

func TestStaleIndexWarning(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	file := filepath.Join(workspace, "edge-gateway", ".loom")
	handle, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	handle.WriteString("# edited\n")
	handle.Close()

	code, _, stderr := runCLI("list", workspace)
	if code != 0 || !strings.Contains(stderr, "WARNING: the index is out of date") || !strings.Contains(stderr, filepath.Join("edge-gateway", ".loom")) {
		t.Errorf("list after edit: exit %d, stderr %q", code, stderr)
	}
}

func TestNothingIsWrittenOnBadInvocations(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	for _, args := range [][]string{{"foo"}, {"show"}, {"show", "app"}, {"trace"}, {"list", "a", "b"}, {"trace", ".", "api-gateway", "0"}, {"index", "--force"}} {
		if code, _, _ := runCLI(args...); code != 1 {
			t.Errorf("dustloom %s: exit %d, want 1", strings.Join(args, " "), code)
		}
	}
	assertMissing(t, filepath.Join(dir, ".dustloom"))
}

func TestEnvOption(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)

	if out := mustRun(t, "list", workspace, "--env", "stage"); strings.Count(out, "\n") != 35 || strings.Contains(out, "app:eta") ||
		!strings.Contains(out, "app:recs") {
		t.Errorf("list --env stage = %q, want 35 entities with recs and without eta", out)
	}
	if out := mustRun(t, "trace", workspace, "dispatch", "--env=stage", "1"); out != "dispatch --CONSUMES--> kafka:kafka-events (Event bus)\n"+
		"dispatch --PUBLISHES--> kafka:kafka-events (Event bus)\n"+
		"dispatch --READS--> postgres:geo-db (Logistics database)\ndispatch --READS--> redis:redis-geo (Live courier positions)\n"+
		"dispatch --WRITES--> postgres:geo-db (Logistics database)\n"+
		"dispatch --DATA_FROM--> app:orders (Orders) via kafka-events: orders.accepted, orders.cancelled\n"+
		"dispatch --DATA_FROM--> app:tracking (Tracking) via redis-geo: courier:loc:*, couriers:available:*\n" {
		t.Errorf("trace dispatch --env=stage = %q", out)
	}
	if out := mustRun(t, "trace", "--env", "prod", workspace, "dispatch", "1"); strings.Count(out, "\n") != 8 ||
		!strings.Contains(out, "dispatch --HTTP--> app:eta") {
		t.Errorf("trace --env prod dispatch 1 = %q, want six edges including eta, and two data flows", out)
	}
	if out := mustRun(t, "trace", "--env", "prod", workspace, "api-gateway", "1"); strings.Count(out, "\n") != 12 ||
		strings.Contains(out, "app:recs") {
		t.Errorf("trace --env prod api-gateway 1 = %q, want eleven edges without recs, and the data flow from identity", out)
	}

	for _, args := range [][]string{
		{"check", workspace, "--env", "prod"},
		{"list", workspace, "--env"},
		{"list", workspace, "--env="},
		{"trace", workspace, "eta", "--env", "stage"},
	} {
		if code, _, _ := runCLI(args...); code != 1 {
			t.Errorf("dustloom %s: exit %d, want 1", strings.Join(args, " "), code)
		}
	}
}

func TestHelp(t *testing.T) {
	if code, stdout, _ := runCLI("--help"); code != 0 || !strings.Contains(stdout, "Usage:") {
		t.Errorf("--help: exit %d", code)
	}
	if code, _, stderr := runCLI(); code != 1 || !strings.Contains(stderr, "Usage:") {
		t.Errorf("no arguments: exit %d", code)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTraceUp(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	// In stage, eta is not deployed, so nothing reaches redis-geo through it.
	want := "redis-geo <--READS-- app:dispatch (Dispatch)\n" +
		"dispatch <--HTTP-- app:api-gateway (API gateway)\n" +
		"api-gateway <--HTTP-- web-app:courier-pwa (Courier app)\n" +
		"api-gateway <--HTTP-- web-app:customer-web (Customer web)\n" +
		"redis-geo <--READS-- app:tracking (Tracking)\n" +
		"tracking <--HTTP-- app:api-gateway (API gateway)\n" +
		"tracking <--HTTP-- web-app:courier-pwa (Courier app)\n" +
		"redis-geo <--WRITES-- app:tracking (Tracking)\n"
	if out := mustRun(t, "trace", workspace, "redis-geo", "--up", "--env", "stage"); out != want {
		t.Errorf("trace --up --env stage =\n%s\nwant\n%s", out, want)
	}
	if out := mustRun(t, "trace", workspace, "redis-geo", "--up", "--env", "prod"); !strings.Contains(out, "redis-geo <--READS-- app:eta (ETA prediction)\n") {
		t.Errorf("trace --up --env prod = %q, want eta", out)
	}
	if out := mustRun(t, "trace", workspace, "customer-web", "--up"); out != "No incoming edges to web-app:customer-web\n" {
		t.Errorf("trace customer-web --up = %q", out)
	}
}

func TestProblemCodes(t *testing.T) {
	workspace := copyExamples(t)
	writeTestFile(t, filepath.Join(workspace, "svc", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n")
	if _, _, stderr := runCLI("check", workspace); !strings.Contains(stderr, `links to dangling id "ghost": it is not declared under `) ||
		!strings.HasSuffix(stderr, " [dangling-link]\n") {
		t.Errorf("stderr = %q, want the code after the message", stderr)
	}
}

func TestJSONFormat(t *testing.T) {
	workspace := copyExamples(t)
	writeTestFile(t, filepath.Join(workspace, "svc", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n")

	var check struct {
		OK       bool `json:"ok"`
		Entities int  `json:"entities"`
		Dangling int  `json:"dangling"`
		Errors   int  `json:"errors"`
		Problems []struct {
			Severity, Code, File, Entity, Message string
			Line                                  int
		} `json:"problems"`
	}
	code, stdout, stderr := runCLI("check", workspace, "--strict", "--format", "json")
	if err := json.Unmarshal([]byte(stdout), &check); err != nil || code != 1 || stderr != "" {
		t.Fatalf("check --format json: exit %d, %v\nstdout %s\nstderr %s", code, err, stdout, stderr)
	}
	p := check.Problems
	if check.OK || check.Errors != 1 || check.Entities != 38 || check.Dangling != 1 || len(p) != 1 ||
		p[0].Severity != "error" || p[0].Code != "dangling-link" || p[0].Entity != "svc" || p[0].Line != 6 ||
		!strings.HasPrefix(p[0].Message, `links to dangling id "ghost"`) {
		t.Errorf("check = %+v", check)
	}

	mustRun(t, "index", workspace)
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(mustRun(t, "list", workspace, "--format=json")), &nodes); err != nil || len(nodes) != 38 {
		t.Fatalf("list --format json: %v, %d nodes", err, len(nodes))
	}
	if nodes[0]["id"] != "api-gateway" || nodes[0]["source"] == nil {
		t.Errorf("first node = %v", nodes[0])
	}

	var shown map[string]any
	if err := json.Unmarshal([]byte(mustRun(t, "show", workspace, "app", "ghost", "--format", "json")), &shown); err != nil ||
		shown["dangling"] != true || shown["source"] != nil {
		t.Errorf("show ghost = %v, %v", shown, err)
	}

	var trace struct {
		Start, Direction string
		Edges            []struct {
			Depth          int
			From, Type, To string
			Dangling       bool
			Link           map[string]any
		}
	}
	if err := json.Unmarshal([]byte(mustRun(t, "trace", workspace, "reporting", "--up", "--format", "json")), &trace); err != nil {
		t.Fatal(err)
	}
	if trace.Start != "app:reporting" || trace.Direction != "up" || len(trace.Edges) != 2 ||
		trace.Edges[0].From != "app:merchant-bff" || trace.Edges[0].To != "app:reporting" || trace.Edges[0].Link["endpoints"] == nil ||
		trace.Edges[1].From != "web-app:merchant-portal" || trace.Edges[1].Depth != 2 {
		t.Errorf("trace = %+v", trace)
	}

	var version map[string]any
	if err := json.Unmarshal([]byte(mustRun(t, "version", "--format", "json")), &version); err != nil ||
		version["format"] != 1.0 || version["dustloom"] == "" {
		t.Errorf("version = %v, %v", version, err)
	}
}

func TestGitHubFormat(t *testing.T) {
	workspace := copyExamples(t)
	writeTestFile(t, filepath.Join(workspace, "svc", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n    langauge: go\n")
	chdir(t, workspace)
	code, stdout, stderr := runCLI("check", "--format", "github")
	want := "::error file=svc/.loom,line=8,title=dustloom unknown-field::unknown field \"langauge\" in entity\n"
	if code != 1 || !strings.HasPrefix(stdout, want) || !strings.Contains(stderr, "Found 1 error(s)") {
		t.Errorf("exit %d\nstdout %q\nstderr %q\nwant stdout starting with %q", code, stdout, stderr, want)
	}
	if !strings.Contains(stdout, "::warning file=svc/.loom,line=6,title=dustloom dangling-link::app \"svc\": links to dangling id \"ghost\"") {
		t.Errorf("stdout = %q, want a dangling-link warning", stdout)
	}
}

func TestDiff(t *testing.T) {
	workspace := copyExamples(t)
	code, _, stderr := runCLI("diff", workspace)
	if code != 1 || !strings.Contains(stderr, "run 'dustloom index' first") {
		t.Errorf("diff without index: exit %d, stderr %q", code, stderr)
	}
	mustRun(t, "index", workspace)
	if out := mustRun(t, "diff", workspace); out != "No changes since the last index\n" {
		t.Errorf("diff = %q", out)
	}

	notifications := filepath.Join(workspace, "notifications", ".loom")
	data, _ := os.ReadFile(notifications)
	writeTestFile(t, notifications, strings.NewReplacer("owner: team-consumer", "owner: team-engagement", "access: write", "access: readwrite").Replace(string(data)))
	if err := os.Remove(filepath.Join(workspace, "customer-web", ".loom")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(workspace, "audit", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: audit\n    links:\n      - type: http\n        to: orders\n")
	want := "+ app:audit\n" +
		"~ app:notifications: owner\n" +
		"- web-app:customer-web\n" +
		"+ audit --HTTP--> orders\n" +
		"- customer-web --HTTP--> api-gateway\n" +
		"+ notifications --READS--> events-lake\n" +
		"~ notifications --WRITES--> events-lake: access\n"
	if out := mustRun(t, "diff", workspace); out != want {
		t.Errorf("diff =\n%s\nwant\n%s", out, want)
	}
	var diff struct{ Entities, Edges []map[string]any }
	if err := json.Unmarshal([]byte(mustRun(t, "diff", workspace, "--format", "json")), &diff); err != nil ||
		len(diff.Entities) != 3 || len(diff.Edges) != 4 {
		t.Errorf("diff --format json = %+v, %v", diff, err)
	}

	writeTestFile(t, filepath.Join(workspace, "bad", ".loom"), "loom: 1\nentities:\n  - kind: app\n")
	if code, _, stderr := runCLI("diff", workspace); code != 1 || !strings.Contains(stderr, "fix them to compare with the index") {
		t.Errorf("diff with errors: exit %d, stderr %q", code, stderr)
	}
}

func TestUsage(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	chdir(t, workspace)
	want := "topic orders.delivered on kafka:kafka-events\n" +
		"  publishes  app:orders                        orders/.loom:37\n" +
		"  consumes   app:event-sink  group event-sink  data-platform/.loom:17\n" +
		"  consumes   app:loyalty     group loyalty     loyalty/.loom:17\n" +
		"  consumes   app:payouts     group payouts     payments/.loom:45\n"
	if out := mustRun(t, "usage", "orders.delivered"); out != want {
		t.Errorf("usage orders.delivered =\n%s\nwant\n%s", out, want)
	}
	if out := mustRun(t, "usage", ".", "order_events"); !strings.Contains(out, "app:recs") {
		t.Errorf("usage order_events = %q, want recs", out)
	}
	if out := mustRun(t, "usage", ".", "order_events", "--env", "prod"); strings.Contains(out, "recs") || !strings.Contains(out, "app:reporting") {
		t.Errorf("usage --env prod = %q, want reporting and no recs", out)
	}
	if out := mustRun(t, "usage", "--on", "rabbit-jobs", "."); !strings.Contains(out, "queue menu-imports on rabbitmq:rabbit-jobs") ||
		!strings.Contains(out, "exchange notifications on rabbitmq:rabbit-jobs") {
		t.Errorf("usage --on rabbit-jobs = %q", out)
	}
	if out := mustRun(t, "usage", "nothing"); out != "No links use \"nothing\"\n" {
		t.Errorf("usage nothing = %q", out)
	}
	var uses []map[string]any
	if err := json.Unmarshal([]byte(mustRun(t, "usage", "courier_earnings", "--format", "json")), &uses); err != nil || len(uses) != 1 ||
		uses[0]["role"] != "reads and writes" || uses[0]["on"] != "mysql:finance-db" || uses[0]["source"] == nil {
		t.Errorf("usage courier_earnings --format json = %v, %v", uses, err)
	}
	if out := mustRun(t, "show", "app", "payouts"); !strings.Contains(out, "deploy:\n  prod-eu/payments (prod)\n  stage-eu/payments (stage)\n") ||
		!strings.Contains(out, "links:\n  kafka -> kafka-events: consume payments.captured, payments.refunded, orders.delivered; group payouts\n") {
		t.Errorf("show app payouts = %q", out)
	}
}

func TestVersion(t *testing.T) {
	out := mustRun(t, "version")
	if !strings.HasPrefix(out, "dustloom ") || !strings.Contains(out, "format: loom 1\nindex schema: ") {
		t.Errorf("version = %q", out)
	}
	if again := mustRun(t, "--version"); again != out {
		t.Errorf("--version = %q, want %q", again, out)
	}
}

func TestOptionsArePerCommand(t *testing.T) {
	workspace := copyExamples(t)
	mustRun(t, "index", workspace)
	for args, want := range map[string]string{
		"list --up":                      "--up is only supported by trace",
		"list --format github":           "--format github is only supported by check and index",
		"trace api-gateway --format xml": `unknown format "xml": use text, json, or github`,
		"show --strict app api-gateway":  "--strict is only supported by check and index",
		"version extra":                  "usage: dustloom version",
		"check --format":                 "--format needs a value",
		"diff --env prod":                "--env is only supported by list, trace, and usage",
		"list --on kafka-events":         "--on is only supported by usage",
		"usage":                          "usage: dustloom usage [root] <name>",
		"usage --on nope":                `entity "nope" not found`,
	} {
		fields := strings.Fields(args)
		if fields[0] != "version" {
			fields = append(fields[:1], append([]string{workspace}, fields[1:]...)...)
		}
		if code, _, stderr := runCLI(fields...); code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("dustloom %s: exit %d, stderr %q, want %q", args, code, stderr, want)
		}
	}
}

func TestMCPArguments(t *testing.T) {
	for args, want := range map[string]string{
		"mcp /does/not/exist": "does not exist",
		"mcp a b":             "usage: dustloom mcp [root]",
		"mcp --format json":   "--format json is only supported by",
		"mcp --strict":        "--strict is only supported by check and index",
	} {
		if code, _, stderr := runCLI(strings.Fields(args)...); code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("dustloom %s: exit %d, stderr %q, want %q", args, code, stderr, want)
		}
	}
}

func TestUIArguments(t *testing.T) {
	for args, want := range map[string]string{
		"ui --port abc":      `invalid port "abc"`,
		"ui --port 70000":    `invalid port "70000"`,
		"ui /does/not/exist": "does not exist",
		"list --port 7749":   "--port is only supported by ui",
		"ui --format json":   "--format json is only supported by",
	} {
		if code, _, stderr := runCLI(strings.Fields(args)...); code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("dustloom %s: exit %d, stderr %q, want %q", args, code, stderr, want)
		}
	}
}

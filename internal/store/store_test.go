package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blackfish9663/dustloom/internal/loom"
)

const examplesRoot = "../../examples/Projects"

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// index validates root and writes it to the database at path.
func index(t *testing.T, root, path string) {
	t.Helper()
	workspace, problems := loom.IndexRoot(root)
	if loom.CountErrors(problems) > 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	db, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Replace(workspace); err != nil {
		t.Fatal(err)
	}
}

func openReadOnly(t *testing.T, path string) *Store {
	t.Helper()
	db, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// examples indexes the example workspace into a path that contains a space.
func examples(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "with space", "graph.db")
	index(t, examplesRoot, path)
	return openReadOnly(t, path)
}

// lines renders steps compactly as "from --TYPE--> kind:to".
func lines(steps []Step) string {
	var out []string
	for _, step := range steps {
		out = append(out, fmt.Sprintf("%d %s --%s--> %s:%s", step.Depth, step.From.ID, step.Type, step.To.Kind, step.To.ID))
	}
	return strings.Join(out, "\n")
}

func keys(nodes []Node) string {
	var out []string
	for _, node := range nodes {
		out = append(out, node.Key())
	}
	return strings.Join(out, " ")
}

func TestGet(t *testing.T) {
	db := examples(t)
	app, err := db.Get("app", "api-gateway")
	if err != nil {
		t.Fatal(err)
	}
	if app.Entity.Name != "API gateway" || app.Entity.Language != "go" || app.Source.Line != 5 ||
		!strings.HasSuffix(app.Source.Path, filepath.Join("edge-gateway", ".loom")) || len(app.Entity.Links) != 11 {
		t.Errorf("get app api-gateway = %+v", app)
	}
	redis, err := db.Get("redis", "redis-sessions")
	if err != nil || redis.Entity.Mode != "sentinel" {
		t.Errorf("get redis redis-sessions = %+v, %v", redis, err)
	}
	if _, err := db.Get("app", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want not found", err)
	}
}

func TestTrace(t *testing.T) {
	db := examples(t)
	start, steps, err := db.Trace("menu-importer", 3, "", false)
	if err != nil {
		t.Fatal(err)
	}
	want := "1 menu-importer --CONSUMES--> rabbitmq:rabbit-jobs\n" +
		"1 menu-importer --HTTP--> app:catalog\n" +
		"2 catalog --CONSUMES--> kafka:kafka-events\n" +
		"2 catalog --PUBLISHES--> kafka:kafka-events\n" +
		"2 catalog --READS--> postgres:pg-core\n" +
		"2 catalog --READS--> redis:redis-cache\n" +
		"2 catalog --WRITES--> postgres:pg-core\n" +
		"2 catalog --WRITES--> redis:redis-cache\n" +
		// It consumes a queue merchant-bff publishes to: a data flow, followed
		// from the start only.
		"1 menu-importer --DATA_FROM--> app:merchant-bff\n" +
		"2 merchant-bff --CONSUMES--> kafka:kafka-events\n" +
		"2 merchant-bff --HTTP--> app:catalog\n" +
		"2 merchant-bff --HTTP--> app:orders\n" +
		"3 orders --CONSUMES--> kafka:kafka-events\n" +
		"3 orders --HTTP--> app:cart\n" +
		"3 orders --HTTP--> app:payments\n" +
		"3 orders --HTTP--> app:pricing\n" +
		"3 orders --PUBLISHES--> kafka:kafka-events\n" +
		"3 orders --PUBLISHES--> rabbitmq:rabbit-jobs\n" +
		"3 orders --READS--> postgres:orders-db\n" +
		"3 orders --WRITES--> postgres:orders-db\n" +
		"2 merchant-bff --HTTP--> app:reporting\n" +
		"3 reporting --READS--> mongodb:events-lake\n" +
		"3 reporting --READS--> mysql:finance-db\n" +
		"2 merchant-bff --PUBLISHES--> kafka:kafka-events\n" +
		"2 merchant-bff --PUBLISHES--> rabbitmq:rabbit-jobs\n" +
		"2 merchant-bff --READS--> redis:redis-sessions"
	if start.Key() != "app:menu-importer" || lines(steps) != want {
		t.Errorf("trace = %s\n%s", start.Key(), lines(steps))
	}
	if steps[0].Link.Consume[0].Queue != "menu-imports" || steps[0].Declared.Line == 0 {
		t.Errorf("step = %+v, want link properties and source", steps[0])
	}
	if _, steps, _ := db.Trace("menu-importer", 1, "", false); lines(steps) != "1 menu-importer --CONSUMES--> rabbitmq:rabbit-jobs\n"+
		"1 menu-importer --HTTP--> app:catalog\n1 menu-importer --DATA_FROM--> app:merchant-bff" {
		t.Errorf("trace depth 1 = %s", lines(steps))
	}

	start, steps, err = db.Trace("customer-web", 1, "", false)
	if err != nil || start.Key() != "web-app:customer-web" || lines(steps) != "1 customer-web --HTTP--> app:api-gateway" ||
		steps[0].Link.Via != "https://api.example-delivery.com" {
		t.Errorf("trace customer-web = %s %s %v, want its gateway call with via", start.Key(), lines(steps), err)
	}
	if _, _, err := db.Trace("missing", 3, "", false); err == nil {
		t.Error("trace of a missing entity succeeded")
	}
}

func TestTraceUp(t *testing.T) {
	db := examples(t)
	start, steps, err := db.Trace("search-mongo", 3, "", true)
	if err != nil {
		t.Fatal(err)
	}
	// Edges keep their real direction; the walk goes from target to initiator.
	want := "1 search --READS--> mongodb:search-mongo\n" +
		"2 api-gateway --HTTP--> app:search\n" +
		"3 courier-pwa --HTTP--> app:api-gateway\n" +
		"3 customer-web --HTTP--> app:api-gateway\n" +
		"1 search --WRITES--> mongodb:search-mongo"
	if start.Key() != "mongodb:search-mongo" || lines(steps) != want {
		t.Errorf("trace --up =\n%s\nwant\n%s", lines(steps), want)
	}
	// Up, the readers of what orders publishes depend on it too.
	_, steps, err = db.Trace("orders", 1, "", true)
	if err != nil || lines(steps) != "1 api-gateway --HTTP--> app:orders\n1 merchant-bff --HTTP--> app:orders\n"+
		"1 dispatch --DATA_FROM--> app:orders\n1 event-sink --DATA_FROM--> app:orders\n1 loyalty --DATA_FROM--> app:orders\n"+
		"1 merchant-bff --DATA_FROM--> app:orders\n1 notifications --DATA_FROM--> app:orders\n"+
		"1 payments --DATA_FROM--> app:orders\n1 payouts --DATA_FROM--> app:orders" {
		t.Errorf("trace orders --up = %s, %v", lines(steps), err)
	}
	if flow := steps[len(steps)-1]; flow.Link.Via != "kafka-events" || len(flow.Link.Consume) != 1 ||
		flow.Link.Consume[0].Topic != "orders.delivered" || !strings.HasSuffix(flow.Declared.Path, "payments/.loom") {
		t.Errorf("payouts flow = %+v, want the topic, the broker, and payouts' consume link", flow)
	}
	if _, steps, _ := db.Trace("customer-web", 3, "", true); len(steps) != 0 {
		t.Errorf("nothing calls customer-web, got %s", lines(steps))
	}
	// eta runs only in prod and recs only in stage, so each disappears from the other.
	_, steps, err = db.Trace("events-lake", 1, "stage", true)
	if err != nil || lines(steps) != "1 fraud --READS--> mongodb:events-lake\n1 recs --READS--> mongodb:events-lake\n"+
		"1 reporting --READS--> mongodb:events-lake\n1 event-sink --WRITES--> mongodb:events-lake\n1 notifications --WRITES--> mongodb:events-lake" {
		t.Errorf("trace --up --env stage = %s, %v", lines(steps), err)
	}
	_, steps, err = db.Trace("events-lake", 1, "prod", true)
	if err != nil || lines(steps) != "1 eta --READS--> mongodb:events-lake\n1 fraud --READS--> mongodb:events-lake\n"+
		"1 reporting --READS--> mongodb:events-lake\n1 event-sink --WRITES--> mongodb:events-lake\n1 notifications --WRITES--> mongodb:events-lake" {
		t.Errorf("trace --up --env prod = %s, %v", lines(steps), err)
	}
}

func TestEnvironmentFilter(t *testing.T) {
	db := examples(t)

	// dispatch's prod-only link to eta disappears in stage.
	_, steps, err := db.Trace("dispatch", 1, "stage", false)
	if err != nil {
		t.Fatal(err)
	}
	want := "1 dispatch --CONSUMES--> kafka:kafka-events\n" +
		"1 dispatch --PUBLISHES--> kafka:kafka-events\n" +
		"1 dispatch --READS--> postgres:geo-db\n" +
		"1 dispatch --READS--> redis:redis-geo\n" +
		"1 dispatch --WRITES--> postgres:geo-db\n" +
		"1 dispatch --DATA_FROM--> app:orders\n" +
		"1 dispatch --DATA_FROM--> app:tracking"
	if lines(steps) != want {
		t.Errorf("trace --env stage =\n%s\nwant\n%s", lines(steps), want)
	}
	if _, steps, _ := db.Trace("dispatch", 1, "prod", false); len(steps) != 8 || !strings.Contains(lines(steps), "dispatch --HTTP--> app:eta") {
		t.Errorf("trace --env prod = %s, want all eight edges, including eta", lines(steps))
	}
	if _, _, err := db.Trace("eta", 3, "stage", false); err == nil || !strings.Contains(err.Error(), "app:eta is not deployed in stage") {
		t.Errorf("trace eta in stage: err = %v", err)
	}

	stage, err := db.List("stage")
	if err != nil {
		t.Fatal(err)
	}
	prod, err := db.List("prod")
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(stage); len(stage) != 35 || strings.Contains(got, "app:eta") || !strings.Contains(got, "app:recs") {
		t.Errorf("list --env stage = %s, want every entity except eta", got)
	}
	if got := keys(prod); len(prod) != 35 || strings.Contains(got, "app:recs") || !strings.Contains(got, "app:eta") {
		t.Errorf("list --env prod = %s, want every entity except recs", got)
	}
}

// step returns the only step of the given type, or fails.
func step(t *testing.T, steps []Step, typ string) Step {
	t.Helper()
	var found []Step
	for _, s := range steps {
		if s.Type == typ {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d %s steps in %s", len(found), typ, lines(steps))
	}
	return found[0]
}

func TestMessagingPropertiesRoundTrip(t *testing.T) {
	db := examples(t)
	_, steps, err := db.Trace("notifications", 1, "", false)
	if err != nil || len(steps) != 5 { // 3 links, and data from orders and payouts
		t.Fatalf("trace notifications = %s, %v", lines(steps), err)
	}
	consumes := step(t, steps, "CONSUMES").Link
	consume := consumes.Consume
	if consumes.VHost != "/notify" || len(consume) != 3 || consume[0].Queue != "notify.push" || consume[0].Exchange != "notifications" ||
		strings.Join(consume[1].RoutingKeys, ",") != "order.confirmed,order.cancelled,payout.*" {
		t.Errorf("CONSUMES properties = %+v", consumes)
	}

	_, steps, _ = db.Trace("merchant-bff", 1, "", false)
	var publish []string
	for _, s := range steps {
		if s.Type == "PUBLISHES" && s.To.Kind == "rabbitmq" {
			for _, p := range s.Link.Publish {
				publish = append(publish, p.Exchange+"/"+p.Queue)
			}
		}
	}
	if strings.Join(publish, ",") != "/menu-imports" {
		t.Errorf("merchant-bff publishes %v, want the menu-imports queue on the default exchange", publish)
	}

	_, steps, _ = db.Trace("loyalty", 1, "", false)
	kafka := step(t, steps, "CONSUMES").Link
	if kafka.Consume[0].Topic != "orders.delivered" || kafka.Consume[1].Topic != "orders.cancelled" || kafka.Group != "loyalty" {
		t.Errorf("loyalty kafka properties = %+v", kafka)
	}
}

func TestEdgePropertiesAreStored(t *testing.T) {
	db := examples(t)
	var properties, source string
	err := db.db.QueryRow(`SELECT properties, source_file FROM edges WHERE source_id = 'customer-web' AND type = 'HTTP'`).Scan(&properties, &source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(properties, "POST /v1/orders") || !strings.HasSuffix(source, filepath.Join("customer-web", ".loom")) {
		t.Errorf("properties = %s, source = %s", properties, source)
	}
}

func TestReadOnlyStoreCannotWrite(t *testing.T) {
	db := examples(t)
	if _, err := db.db.Exec("DELETE FROM nodes"); err == nil {
		t.Error("write through a read-only store succeeded")
	}
}

func TestOpenReadOnlyWithoutIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dustloom", "graph.db")
	if _, err := OpenReadOnly(path); err == nil || !strings.Contains(err.Error(), "run 'dustloom index' first") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Error("OpenReadOnly created a directory")
	}
}

func TestDanglingPlaceholders(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "graph.db")
	writeFile(t, filepath.Join(root, "svc", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n")
	index(t, root, path)
	db := openReadOnly(t, path)

	nodes, err := db.List("")
	if err != nil {
		t.Fatal(err)
	}
	if keys(nodes) != "app:ghost app:svc" || !nodes[0].Entity.Dangling || nodes[0].Source.Path != "" {
		t.Errorf("list = %+v", nodes)
	}
	_, steps, err := db.Trace("svc", 3, "prod", false)
	if err != nil || lines(steps) != "1 svc --HTTP--> app:ghost" || !steps[0].To.Dangling {
		t.Errorf("trace = %s, %v", lines(steps), err)
	}
	_, steps, err = db.Trace("ghost", 3, "", true)
	if err != nil || lines(steps) != "1 svc --HTTP--> app:ghost" {
		t.Errorf("trace --up = %s, %v", lines(steps), err)
	}
}

func TestWorkspaceRoundTrip(t *testing.T) {
	workspace, _ := loom.IndexRoot(examplesRoot)
	path := filepath.Join(t.TempDir(), "graph.db")
	index(t, examplesRoot, path)
	stored, err := openReadOnly(t, path).Workspace()
	if err != nil {
		t.Fatal(err)
	}
	if diff := loom.Compare(workspace, stored); !diff.Empty() {
		t.Errorf("stored graph differs from the files: %+v", diff)
	}
}

func TestReplaceRemovesOldEntities(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "graph.db")
	writeFile(t, filepath.Join(root, "infra.loom"), "loom: 1\nentities:\n  - kind: redis\n    id: cache\n  - kind: app\n    id: api\n")
	index(t, root, path)
	writeFile(t, filepath.Join(root, "infra.loom"), "loom: 1\nentities:\n  - kind: redis\n    id: cache\n")
	index(t, root, path)

	nodes, err := openReadOnly(t, path).List("")
	if err != nil {
		t.Fatal(err)
	}
	if keys(nodes) != "redis:cache" {
		t.Errorf("list = %s, want only redis:cache", keys(nodes))
	}
}

func TestStaleDetectsChangedAndDeletedFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "graph.db")
	infra := filepath.Join(root, "infra.loom")
	other := filepath.Join(root, "svc", ".loom")
	writeFile(t, infra, "loom: 1\nentities:\n  - kind: redis\n    id: cache\n")
	writeFile(t, other, "loom: 1\nentities:\n  - kind: app\n    id: svc\n")
	index(t, root, path)
	db := openReadOnly(t, path)

	if changed, err := db.Stale(); err != nil || len(changed) != 0 {
		t.Fatalf("fresh index: changed = %v, err = %v", changed, err)
	}
	writeFile(t, infra, "loom: 1\nentities:\n  - kind: redis\n    id: cache\n    mode: cluster\n")
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	changed, err := db.Stale()
	if err != nil {
		t.Fatal(err)
	}
	resolvedRoot, _ := filepath.EvalSymlinks(root)
	want := []string{filepath.Join(resolvedRoot, "infra.loom"), filepath.Join(resolvedRoot, "svc", ".loom") + " (missing)"}
	if strings.Join(changed, "|") != strings.Join(want, "|") {
		t.Errorf("changed = %q, want %q", changed, want)
	}
}

func TestOldSchemaIsRebuilt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "graph.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE nodes (kind TEXT, id TEXT, name TEXT); INSERT INTO nodes VALUES ('app', 'ghost', 'Ghost')`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	if _, err := OpenReadOnly(path); err == nil || !strings.Contains(err.Error(), "different Dustloom version") {
		t.Errorf("OpenReadOnly on an old schema: err = %v", err)
	}
	index(t, examplesRoot, path)
	rows, err := openReadOnly(t, path).List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 36 || strings.Contains(keys(rows), "ghost") {
		t.Errorf("list after rebuild = %s", keys(rows))
	}
}

// dump returns every stored row in a fixed order.
func dump(t *testing.T, path string) string {
	t.Helper()
	db := openReadOnly(t, path)
	var out strings.Builder
	for _, query := range []string{
		`SELECT kind, id, properties, source_file, source_line FROM nodes ORDER BY kind, id`,
		`SELECT source_kind, source_id, type, target_kind, target_id, properties, source_file, source_line FROM edges ORDER BY 1, 2, 3, 4, 5`,
		`SELECT path, size, mod_time FROM files ORDER BY path`,
	} {
		rows, err := db.db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(&out, values...)
		}
		rows.Close()
	}
	return out.String()
}

func copyExamples(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	paths, err := filepath.Glob(filepath.Join(examplesRoot, "*", "*loom"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(examplesRoot, path)
		writeFile(t, filepath.Join(root, rel), string(data))
	}
	return root
}

func TestIndexingIsIdempotentAndFollowsChanges(t *testing.T) {
	root := copyExamples(t)
	path := filepath.Join(t.TempDir(), "graph.db")
	index(t, root, path)
	first := dump(t, path)
	index(t, root, path)
	if second := dump(t, path); second != first {
		t.Fatalf("re-indexing unchanged files changed the graph:\n%s\nthen:\n%s", first, second)
	}

	// Change eta (no more links), delete customer-web, then compare an updated
	// index with one built from scratch.
	writeFile(t, filepath.Join(root, "eta", ".loom"), "loom: 1\nentities:\n  - kind: app\n    id: eta\n    deploy:\n      - {cluster: prod-eu, env: prod}\n")
	if err := os.Remove(filepath.Join(root, "customer-web", ".loom")); err != nil {
		t.Fatal(err)
	}
	index(t, root, path)
	updated := dump(t, path)
	fresh := filepath.Join(t.TempDir(), "graph.db")
	index(t, root, fresh)
	if scratch := dump(t, fresh); scratch != updated {
		t.Fatalf("updated index differs from a fresh one:\n%s\nfresh:\n%s", updated, scratch)
	}
	for _, gone := range []string{"customer-web", "eta READS", "ETA prediction"} {
		if strings.Contains(updated, gone) {
			t.Errorf("updated index still contains %q:\n%s", gone, updated)
		}
	}
	if !strings.Contains(first, "eta READS") || !strings.Contains(first, "customer-web") {
		t.Fatal("the original index lacks the rows this test expects to disappear")
	}
}

func TestPathAndCreateErrors(t *testing.T) {
	if got := Path("/work"); got != filepath.Join("/work", ".dustloom", "graph.db") {
		t.Errorf("Path = %s", got)
	}
	// A file where the .dustloom directory should be: Create cannot make it.
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".dustloom"), "not a directory")
	if db, err := Create(Path(root)); err == nil {
		db.Close()
		t.Error("Create succeeded where .dustloom is a file")
	}
	// A directory where the database file should be: SQLite cannot open it.
	other := t.TempDir()
	if err := os.MkdirAll(Path(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if db, err := Create(Path(other)); err == nil {
		db.Close()
		t.Error("Create succeeded where graph.db is a directory")
	}
}

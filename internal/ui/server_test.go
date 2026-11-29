package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/store"
)

var assets = fstest.MapFS{
	"index.html":      {Data: []byte("<!doctype html><title>Dustloom</title>")},
	"assets/app-1.js": {Data: []byte("console.log(1)")},
}

// server indexes a copy of the examples and returns a test server for it.
func server(t *testing.T, indexed bool) (*httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join("..", "..", "examples", "Projects")
	paths, _ := filepath.Glob(filepath.Join(source, "*", "*loom"))
	for _, path := range paths {
		rel, _ := filepath.Rel(source, path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755)
		os.WriteFile(filepath.Join(root, rel), data, 0o644)
	}
	root, _ = loom.ResolveRoot(root)
	if indexed {
		workspace, problems := loom.IndexRoot(root)
		if loom.CountErrors(problems) > 0 {
			t.Fatal(problems)
		}
		db, err := store.Create(store.Path(root))
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Replace(workspace); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	ts := httptest.NewServer(Handler(root, "test", assets))
	t.Cleanup(ts.Close)
	return ts, root
}

func get(t *testing.T, ts *httptest.Server, path string, out any) int {
	t.Helper()
	response, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if out != nil {
		if err := json.NewDecoder(response.Body).Decode(out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return response.StatusCode
}

type graphResponse struct {
	Nodes []struct {
		Key      string
		Distance int
		Position [3]float64
	}
	Edges     []struct{ From, Type, To string }
	Total     int
	Truncated bool
}

func TestMeta(t *testing.T) {
	ts, root := server(t, true)
	var meta struct {
		Root     string
		Entities int
		Edges    int
		Index    struct{ Stale bool }
		Facets   struct{ Kinds, Systems, Envs, Clusters, Namespaces []string }
	}
	if code := get(t, ts, "/api/meta", &meta); code != 200 {
		t.Fatalf("status %d", code)
	}
	if meta.Root != root || meta.Entities != 36 || meta.Edges != 95 || meta.Index.Stale ||
		strings.Join(meta.Facets.Envs, ",") != "prod,stage" || strings.Join(meta.Facets.Clusters, ",") != "prod-eu,prod-us,stage-eu" {
		t.Errorf("meta = %+v", meta)
	}
}

func TestGraph(t *testing.T) {
	ts, _ := server(t, true)
	var all graphResponse
	get(t, ts, "/api/graph", &all)
	if len(all.Nodes) != 36 || len(all.Edges) != 95 || all.Truncated {
		t.Errorf("graph = %+v", all)
	}
	var again graphResponse
	get(t, ts, "/api/graph", &again)
	if again.Nodes[0].Position != all.Nodes[0].Position {
		t.Error("positions changed between two identical requests")
	}

	var stage graphResponse
	get(t, ts, "/api/graph?env=stage", &stage)
	// Stage has no eta: its 2 edges and the 3 prod-only links to it are gone.
	if len(stage.Nodes) != 35 || len(stage.Edges) != 90 {
		t.Errorf("stage graph has %d nodes and %d edges, want 35 and 90", len(stage.Nodes), len(stage.Edges))
	}

	var up graphResponse
	get(t, ts, "/api/graph?focus=redis-geo&dir=up&depth=1", &up)
	keys := []string{}
	for _, n := range up.Nodes {
		keys = append(keys, n.Key)
	}
	// 4 edges to redis-geo (tracking reads and writes), plus dispatch and tracking calling eta.
	if strings.Join(keys, " ") != "app:dispatch app:eta redis:redis-geo app:tracking" || len(up.Edges) != 6 {
		t.Errorf("dependents of redis-geo = %v, %d edges", keys, len(up.Edges))
	}

	// Up from orders, the readers of its topics are drawn with DATA_FROM edges
	// to it (and its own flows from those of them it reads from).
	var orders graphResponse
	get(t, ts, "/api/graph?focus=orders&dir=up&depth=1", &orders)
	var flows []string
	for _, e := range orders.Edges {
		switch {
		case e.Type != "DATA_FROM":
		case e.To == "app:orders":
			flows = append(flows, e.From)
		case e.From != "app:orders":
			t.Errorf("flow %+v does not touch the focus", e)
		}
	}
	if strings.Join(flows, " ") != "app:dispatch app:event-sink app:loyalty app:merchant-bff app:notifications app:payments app:payouts" ||
		len(orders.Nodes) != 9 {
		t.Errorf("data readers of orders = %v, %d nodes", flows, len(orders.Nodes))
	}

	var limited graphResponse
	get(t, ts, "/api/graph?limit=2", &limited)
	if len(limited.Nodes) != 2 || limited.Total != 36 || !limited.Truncated {
		t.Errorf("limited graph = %d nodes of %d, truncated %v", len(limited.Nodes), limited.Total, limited.Truncated)
	}

	if code := get(t, ts, "/api/graph?focus=nope", nil); code != 404 {
		t.Errorf("unknown focus: status %d", code)
	}
	if code := get(t, ts, "/api/graph?focus=eta&env=stage", nil); code != 404 {
		t.Errorf("focus outside the environment: status %d", code)
	}
}

func TestEntityPathProblems(t *testing.T) {
	ts, _ := server(t, true)
	var entity struct {
		Key          string
		Entity       loom.Entity
		Source       *Source
		Dependencies []struct{ Entity entityRef }
		Dependents   []struct{ Entity entityRef }
		Affected     int
	}
	get(t, ts, "/api/entity?id=api-gateway", &entity)
	if entity.Key != "app:api-gateway" || entity.Source == nil || len(entity.Dependencies) != 13 || len(entity.Dependents) != 2 || entity.Affected != 2 {
		t.Errorf("entity = %+v", entity)
	}
	var path struct {
		Direction string
		Paths     [][]edgeRef
	}
	get(t, ts, "/api/path?from=redis-cart&to=customer-web", &path)
	if path.Direction != "reverse" || len(path.Paths) != 4 {
		t.Errorf("path = %+v", path)
	}
	var problems struct {
		OK           bool
		Problems     []problem
		IndexDiffers bool `json:"index_differs"`
	}
	get(t, ts, "/api/problems", &problems)
	if !problems.OK || len(problems.Problems) != 0 || problems.IndexDiffers {
		t.Errorf("problems = %+v", problems)
	}
	var results []entityRef
	get(t, ts, "/api/search?q=orders.delivered", &results)
	if len(results) != 5 {
		t.Errorf("search = %+v", results)
	}
}

func TestSourceOnlyServesIndexedFiles(t *testing.T) {
	ts, root := server(t, true)
	var source struct{ Lines []string }
	file := filepath.Join(root, "orders", ".loom")
	if code := get(t, ts, "/api/source?file="+file, &source); code != 200 || len(source.Lines) < 5 {
		t.Errorf("source of an indexed file: status %d, %d lines", code, len(source.Lines))
	}
	for _, file := range []string{"/etc/passwd", filepath.Join(root, ".dustloom", "graph.db"), root + "/orders/../orders/.loom"} {
		if code := get(t, ts, "/api/source?file="+file, nil); code != 404 {
			t.Errorf("source of %s: status %d, want 404", file, code)
		}
	}
}

func TestNoIndex(t *testing.T) {
	ts, _ := server(t, false)
	var body struct{ Error string }
	if code := get(t, ts, "/api/meta", &body); code != 503 || !strings.Contains(body.Error, "run 'dustloom index") {
		t.Errorf("without an index: status %d, %q", code, body.Error)
	}
	var problems struct{ OK, IndexDiffers bool }
	if code := get(t, ts, "/api/problems", &problems); code != 200 || !problems.OK {
		t.Errorf("problems without an index: status %d, %+v", code, problems)
	}
}

func TestStaticFilesAndHostCheck(t *testing.T) {
	ts, _ := server(t, true)
	for path, want := range map[string]string{
		"/":                           "<title>Dustloom",
		"/some/deep/link?node=orders": "<title>Dustloom",
		"/assets/app-1.js":            "console.log",
	} {
		response, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data := make([]byte, 100)
		n, _ := response.Body.Read(data)
		response.Body.Close()
		if response.StatusCode != 200 || !strings.Contains(string(data[:n]), want) {
			t.Errorf("%s: status %d, body %q", path, response.StatusCode, data[:n])
		}
	}
	if code := get(t, ts, "/api/nope", nil); code != 404 {
		t.Errorf("unknown API path: status %d", code)
	}

	request, _ := http.NewRequest("GET", ts.URL+"/api/meta", nil)
	request.Host = "attacker.example:80"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Errorf("foreign Host header: status %d, want 403", response.StatusCode)
	}
	request, _ = http.NewRequest("POST", ts.URL+"/api/meta", nil)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode == 200 {
		t.Error("POST to the API succeeded; it must be read-only")
	}
}

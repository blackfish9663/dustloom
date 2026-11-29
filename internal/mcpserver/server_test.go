package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/blackfish9663/dustloom/internal/loom"
	"github.com/blackfish9663/dustloom/internal/store"
)

// workspace copies the examples to a temporary root and, if indexed, indexes it.
func workspace(t *testing.T, indexed bool) string {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join("..", "..", "examples", "Projects")
	paths, err := filepath.Glob(filepath.Join(source, "*", "*loom"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	for _, path := range paths {
		rel, _ := filepath.Rel(source, path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, rel), string(data))
	}
	root, err = loom.ResolveRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if indexed {
		reindex(t, root)
	}
	return root
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func reindex(t *testing.T, root string) {
	t.Helper()
	ws, problems := loom.IndexRoot(root)
	if loom.CountErrors(problems) > 0 {
		t.Fatal(problems)
	}
	db, err := store.Create(store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Replace(ws); err != nil {
		t.Fatal(err)
	}
}

// connect starts the server for root and returns a connected client session.
func connect(t *testing.T, root string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := New(root, "test").Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

// call invokes a tool and decodes its structured result into out. It
// returns the error text when the tool reports an error.
func call(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any, out any) string {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if result.IsError {
		var texts []string
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				texts = append(texts, text.Text)
			}
		}
		return strings.Join(texts, "\n")
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s: %v\n%s", tool, err, data)
	}
	return ""
}

func TestToolsAreListedAsReadOnly(t *testing.T) {
	session := connect(t, workspace(t, true))
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
		if tool.Description == "" || tool.OutputSchema == nil {
			t.Errorf("%s has no description or output schema", tool.Name)
		}
	}
	if got := strings.Join(names, " "); got != "check_architecture find_usage get_blast_radius get_entity get_entity_neighbors search_architecture trace_path" {
		t.Errorf("tools = %s", got)
	}
}

func TestSearch(t *testing.T) {
	session := connect(t, workspace(t, true))
	var out SearchOutput
	if msg := call(t, session, "search_architecture", map[string]any{"query": "fraud scoring"}, &out); msg != "" {
		t.Fatal(msg)
	}
	if out.Total != 1 || len(out.Entities) != 1 || out.Entities[0].ID != "fraud" || out.Entities[0].Source == nil ||
		out.Entities[0].Source.Line != 5 || strings.Join(out.Entities[0].Environments, ",") != "prod,stage" || out.Index.Stale {
		t.Errorf("search fraud scoring = %+v", out)
	}
	if call(t, session, "search_architecture", map[string]any{"limit": 2}, &out); out.Total != 36 || len(out.Entities) != 2 || !out.Truncated {
		t.Errorf("search with limit = %+v", out)
	}
	if call(t, session, "search_architecture", map[string]any{"kind": "app", "env": "stage"}, &out); out.Total != 19 {
		t.Errorf("apps in stage = %+v, want all 20 apps but eta", out)
	}
}

func TestGetEntityAndNeighbors(t *testing.T) {
	session := connect(t, workspace(t, true))
	var entity EntityOutput
	if msg := call(t, session, "get_entity", map[string]any{"id": "api-gateway"}, &entity); msg != "" {
		t.Fatal(msg)
	}
	if entity.Entity.Name != "API gateway" || len(entity.Entity.Links) != 11 || len(entity.Entity.Deploy) != 3 ||
		entity.Dependencies != 12 || entity.Dependents != 2 || entity.Source == nil {
		t.Errorf("get_entity api-gateway = %+v", entity)
	}
	if msg := call(t, session, "get_entity", map[string]any{"id": "nope"}, &entity); !strings.Contains(msg, `entity "nope" not found; use search_architecture`) {
		t.Errorf("missing entity: %q", msg)
	}

	var neighbors NeighborsOutput
	if msg := call(t, session, "get_entity_neighbors", map[string]any{"id": "api-gateway"}, &neighbors); msg != "" {
		t.Fatal(msg)
	}
	deps, dependents := neighbors.Dependencies, neighbors.Dependents
	if len(deps) != 12 || deps[0].Entity.ID != "cart" || deps[0].Edge.From != "app:api-gateway" || deps[0].Edge.To != "app:cart" ||
		strings.Join(deps[0].Edge.Link.Endpoints, ",") != "* /v1/cart" || deps[0].Edge.Source == nil ||
		len(dependents) != 2 || dependents[0].Entity.ID != "courier-pwa" || dependents[0].Edge.From != "web-app:courier-pwa" {
		t.Errorf("neighbors api-gateway = %+v", neighbors)
	}
	call(t, session, "get_entity_neighbors", map[string]any{"id": "api-gateway", "env": "prod"}, &neighbors)
	if len(neighbors.Dependencies) != 11 {
		t.Errorf("neighbors in prod = %+v, want no recs (stage only)", neighbors.Dependencies)
	}
}

// TestEveryEntityMatchesOutputSchemas calls the tools that return links on
// every entity, so each link shape (Kafka topics as text, RabbitMQ queue
// entries as objects) is checked against the declared output schemas.
func TestEveryEntityMatchesOutputSchemas(t *testing.T) {
	session := connect(t, workspace(t, true))
	var search SearchOutput
	if msg := call(t, session, "search_architecture", map[string]any{"limit": 100}, &search); msg != "" {
		t.Fatal(msg)
	}
	if search.Total != len(search.Entities) {
		t.Fatalf("search returned %d of %d entities", len(search.Entities), search.Total)
	}
	for _, e := range search.Entities {
		var entity EntityOutput
		if msg := call(t, session, "get_entity", map[string]any{"id": e.ID}, &entity); msg != "" {
			t.Errorf("get_entity %s: %s", e.ID, msg)
		}
		var neighbors NeighborsOutput
		if msg := call(t, session, "get_entity_neighbors", map[string]any{"id": e.ID}, &neighbors); msg != "" {
			t.Errorf("get_entity_neighbors %s: %s", e.ID, msg)
		}
		var blast BlastRadiusOutput
		if msg := call(t, session, "get_blast_radius", map[string]any{"id": e.ID}, &blast); msg != "" {
			t.Errorf("get_blast_radius %s: %s", e.ID, msg)
		}
	}

	var entity EntityOutput
	call(t, session, "get_entity", map[string]any{"id": "orders"}, &entity)
	var topics []string
	for _, link := range entity.Entity.Links {
		if link.Type == "kafka" {
			for _, c := range link.Consume {
				topics = append(topics, c.Topic)
			}
		}
	}
	if strings.Join(topics, ",") != "merchant.order-decisions,dispatch.courier-assigned,deliveries.status-changed,payments.failed" {
		t.Errorf("orders consumes %q", topics)
	}
	call(t, session, "get_entity", map[string]any{"id": "notifications"}, &entity)
	if c := entity.Entity.Links[0].Consume; len(c) != 3 || c[0].Queue != "notify.push" || c[0].Exchange != "notifications" ||
		strings.Join(c[0].RoutingKeys, ",") != "order.*" {
		t.Errorf("notifications consumes %+v", c)
	}
}

func TestBlastRadiusIncludesDataReaders(t *testing.T) {
	session := connect(t, workspace(t, true))
	var out BlastRadiusOutput
	if msg := call(t, session, "get_blast_radius", map[string]any{"id": "orders"}, &out); msg != "" {
		t.Fatal(msg)
	}
	var payouts *Affected
	for i, a := range out.Affected {
		if a.Entity.ID == "payouts" {
			payouts = &out.Affected[i]
		}
	}
	if payouts == nil || payouts.Distance != 1 || payouts.Via.Type != "DATA_FROM" || payouts.Via.From != "app:payouts" ||
		payouts.Via.To != "app:orders" || payouts.Via.Link.Via != "kafka-events" || len(payouts.Via.Link.Consume) != 1 ||
		payouts.Via.Link.Consume[0].Topic != "orders.delivered" || payouts.Via.Source == nil {
		t.Errorf("payouts in the blast radius of orders = %+v", payouts)
	}
	if out.Total != 11 {
		t.Errorf("blast radius of orders = %d entities, want 11: 2 callers, 6 data readers, 3 web apps", out.Total)
	}
}

func TestBlastRadius(t *testing.T) {
	session := connect(t, workspace(t, true))
	var out BlastRadiusOutput
	if msg := call(t, session, "get_blast_radius", map[string]any{"id": "redis-geo"}, &out); msg != "" {
		t.Fatal(msg)
	}
	var got []string
	for _, a := range out.Affected {
		got = append(got, a.Entity.ID+"@"+string(rune('0'+a.Distance))+" via "+a.Via.From+" "+a.Via.Type+" "+a.Via.To)
	}
	want := "dispatch@1 via app:dispatch READS redis:redis-geo, eta@1 via app:eta READS redis:redis-geo, " +
		"tracking@1 via app:tracking READS redis:redis-geo, api-gateway@2 via app:api-gateway HTTP app:dispatch, " +
		"search@2 via app:search HTTP app:eta, courier-pwa@2 via web-app:courier-pwa HTTP app:tracking, " +
		"customer-web@3 via web-app:customer-web HTTP app:api-gateway"
	if strings.Join(got, ", ") != want || out.Total != 7 || out.Truncated || out.Depth != 5 {
		t.Errorf("blast radius =\n%s\nwant\n%s", strings.Join(got, ", "), want)
	}
	call(t, session, "get_blast_radius", map[string]any{"id": "redis-geo", "limit": 1, "depth": 99}, &out)
	if len(out.Affected) != 1 || out.Total != 7 || !out.Truncated || out.Depth != 10 {
		t.Errorf("bounded blast radius = %+v", out)
	}
	call(t, session, "get_blast_radius", map[string]any{"id": "redis-geo", "env": "stage"}, &out)
	if out.Total != 5 {
		t.Errorf("blast radius in stage = %d, want 5 (no eta, so no search)", out.Total)
	}
}

func TestFindUsage(t *testing.T) {
	session := connect(t, workspace(t, true))
	var out UsageOutput
	if msg := call(t, session, "find_usage", map[string]any{"name": "orders.delivered"}, &out); msg != "" {
		t.Fatal(msg)
	}
	var got []string
	for _, use := range out.Uses {
		got = append(got, use.By.ID+" "+use.Role+" "+use.Resource+" "+use.Name+" on "+use.On+" "+use.Detail)
	}
	want := "orders publishes topic orders.delivered on kafka:kafka-events , " +
		"event-sink consumes topic orders.delivered on kafka:kafka-events group event-sink, " +
		"loyalty consumes topic orders.delivered on kafka:kafka-events group loyalty, " +
		"payouts consumes topic orders.delivered on kafka:kafka-events group payouts"
	if strings.Join(got, ", ") != want || out.Total != 4 || out.Uses[0].Source == nil || out.Uses[0].By.Source == nil {
		t.Errorf("find_usage orders.delivered =\n%s\nwant\n%s", strings.Join(got, ", "), want)
	}
	call(t, session, "find_usage", map[string]any{"on": "rabbit-jobs", "limit": 2}, &out)
	if out.Total != 10 || len(out.Uses) != 2 || !out.Truncated {
		t.Errorf("find_usage on rabbit-jobs = %+v", out)
	}
	call(t, session, "find_usage", map[string]any{"name": "courier:loc:*", "env": "stage"}, &out)
	if out.Total != 2 {
		t.Errorf("find_usage in stage = %+v, want tracking and dispatch but not eta", out)
	}
	if msg := call(t, session, "find_usage", nil, &out); !strings.Contains(msg, "give a name") {
		t.Errorf("no arguments: %q", msg)
	}
	if msg := call(t, session, "find_usage", map[string]any{"on": "nope"}, &out); !strings.Contains(msg, `entity "nope" not found`) {
		t.Errorf("missing entity: %q", msg)
	}
}

func TestTracePath(t *testing.T) {
	session := connect(t, workspace(t, true))
	var out PathOutput
	if msg := call(t, session, "trace_path", map[string]any{"from": "customer-web", "to": "redis-cart"}, &out); msg != "" {
		t.Fatal(msg)
	}
	if out.Direction != "forward" || len(out.Paths) != 4 || len(out.Paths[0]) != 3 || out.Paths[0][2].Type != "READS" || len(out.Paths[3]) != 4 {
		t.Errorf("trace_path = %+v", out)
	}
	call(t, session, "trace_path", map[string]any{"from": "redis-cart", "to": "customer-web"}, &out)
	if out.Direction != "reverse" || len(out.Paths) != 4 || out.Paths[0][0].From != "web-app:customer-web" {
		t.Errorf("reverse trace_path = %+v", out)
	}
	call(t, session, "trace_path", map[string]any{"from": "cart", "to": "tracking"}, &out)
	if out.Direction != "none" || len(out.Paths) != 0 {
		t.Errorf("unconnected trace_path = %+v", out)
	}
	if msg := call(t, session, "trace_path", map[string]any{"from": "cart", "to": "cart"}, &out); !strings.Contains(msg, "same entity") {
		t.Errorf("same entity: %q", msg)
	}
}

func TestFreshnessAndCheck(t *testing.T) {
	root := workspace(t, false)
	session := connect(t, root)

	var search SearchOutput
	if msg := call(t, session, "search_architecture", nil, &search); !strings.Contains(msg, "run 'dustloom index") {
		t.Errorf("without an index: %q", msg)
	}
	var check CheckOutput
	if msg := call(t, session, "check_architecture", nil, &check); msg != "" {
		t.Fatal(msg)
	}
	if !check.OK || check.Entities != 36 || !check.IndexDiffers || !strings.HasPrefix(check.IndexHint, "dustloom index ") {
		t.Errorf("check without an index = %+v", check)
	}

	reindex(t, root)
	call(t, session, "check_architecture", nil, &check)
	if check.IndexDiffers {
		t.Errorf("check after index = %+v", check)
	}

	// Change a file: reads are flagged stale; check reports the new problem.
	eta := filepath.Join(root, "eta", ".loom")
	write(t, eta, "loom: 1\nentities:\n  - kind: app\n    id: eta\n    links:\n      - type: http\n        to: ghost\n")
	call(t, session, "search_architecture", nil, &search)
	if !search.Index.Stale || len(search.Index.Changed) != 1 || search.Index.Changed[0] != eta || search.Index.Hint == "" {
		t.Errorf("index state after a change = %+v", search.Index)
	}
	call(t, session, "check_architecture", map[string]any{"strict": true}, &check)
	if check.OK || check.Errors != 1 || check.Problems[0].Code != "dangling-link" || check.Problems[0].Line != 6 ||
		check.Problems[0].Entity != "eta" || !check.IndexDiffers || !strings.HasPrefix(check.IndexHint, "fix the errors") {
		t.Errorf("strict check after a change = %+v", check)
	}
}

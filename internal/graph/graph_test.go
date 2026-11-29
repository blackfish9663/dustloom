package graph

import (
	"fmt"
	"strings"
	"testing"

	"github.com/blackfish9663/dustloom/internal/loom"
)

func examples(t *testing.T) *Graph {
	t.Helper()
	workspace, problems := loom.IndexRoot("../../examples/Projects")
	if loom.CountErrors(problems) > 0 {
		t.Fatal(problems)
	}
	return New(workspace)
}

func ids(entities []loom.Entity) string {
	var out []string
	for _, e := range entities {
		out = append(out, e.ID)
	}
	return strings.Join(out, " ")
}

func edges(list []loom.Edge) string {
	var out []string
	for _, e := range list {
		out = append(out, e.From+" "+e.Type+" "+e.To)
	}
	return strings.Join(out, ", ")
}

func TestSearch(t *testing.T) {
	g := examples(t)
	for _, c := range []struct {
		query Query
		want  string
	}{
		{Query{}, "api-gateway cart catalog dispatch eta event-sink fraud identity loyalty menu-importer merchant-bff notifications orders payments payouts pricing recs reporting search tracking kafka-events events-lake search-mongo finance-db geo-db orders-db payments-db pg-core rabbit-jobs redis-cache redis-cart redis-geo redis-sessions courier-pwa customer-web merchant-portal"},
		{Query{Text: "COURIER redis"}, "redis-geo"},
		{Query{Text: "tier-0"}, "api-gateway dispatch identity orders payments orders-db redis-geo redis-sessions"},
		{Query{Kind: "app", Env: "stage"}, "api-gateway cart catalog dispatch event-sink fraud identity loyalty menu-importer merchant-bff notifications orders payments payouts pricing recs reporting search tracking"},
		{Query{Cluster: "prod-us"}, "api-gateway cart catalog dispatch eta fraud identity loyalty orders payments pricing search tracking search-mongo geo-db orders-db payments-db pg-core redis-cache redis-cart redis-geo redis-sessions"},
		{Query{Text: "orders.delivered"}, "event-sink loyalty orders payouts kafka-events"},
		{Query{Text: "merchant_balances"}, "payouts reporting finance-db"},
		{Query{Text: "postgres"}, "geo-db orders-db payments-db pg-core"},
		{Query{System: "merchant", Text: "portal"}, "merchant-bff merchant-portal"},
		{Query{Text: "nothing-matches"}, ""},
	} {
		if got := ids(g.Search(c.query)); got != c.want {
			t.Errorf("Search(%+v) = %q, want %q", c.query, got, c.want)
		}
	}
}

func TestNeighbors(t *testing.T) {
	g := examples(t)
	if got := edges(g.Dependencies("search", "")); got != "search CONSUMES kafka-events, search HTTP eta, search READS search-mongo, search WRITES search-mongo" {
		t.Errorf("dependencies = %s", got)
	}
	if got := edges(g.Dependencies("search", "stage")); got != "search CONSUMES kafka-events, search READS search-mongo, search WRITES search-mongo" {
		t.Errorf("dependencies in stage = %s", got)
	}
	if got := edges(g.Dependents("redis-geo", "")); got != "dispatch READS redis-geo, eta READS redis-geo, tracking READS redis-geo, tracking WRITES redis-geo" {
		t.Errorf("dependents = %s", got)
	}
}

func TestReach(t *testing.T) {
	g := examples(t)
	var got []string
	for _, r := range g.Reach("redis-geo", "", true, 5) {
		got = append(got, fmt.Sprintf("%s@%d via %s %s", r.Entity.ID, r.Distance, r.Via.From, r.Via.Type))
	}
	want := "dispatch@1 via dispatch READS, eta@1 via eta READS, tracking@1 via tracking READS, " +
		"api-gateway@2 via api-gateway HTTP, search@2 via search HTTP, courier-pwa@2 via courier-pwa HTTP, " +
		"customer-web@3 via customer-web HTTP"
	if strings.Join(got, ", ") != want {
		t.Errorf("blast radius = %s\nwant %s", strings.Join(got, ", "), want)
	}
	if n := len(g.Reach("redis-geo", "", true, 1)); n != 3 {
		t.Errorf("depth 1 reached %d, want 3", n)
	}
	if n := len(g.Reach("redis-geo", "stage", true, 5)); n != 5 {
		t.Errorf("in stage reached %d, want 5 (no eta, so no search)", n)
	}
	if n := len(g.Reach("courier-pwa", "", false, 5)); n != 26 {
		t.Errorf("courier-pwa depends on %d, want 26", n)
	}
}

func TestPaths(t *testing.T) {
	g := examples(t)
	paths, truncated := g.Paths("courier-pwa", "redis-geo", "", 6, 10)
	if len(paths) != 9 || truncated ||
		edges(paths[0]) != "courier-pwa HTTP tracking, tracking READS redis-geo" ||
		edges(paths[2]) != "courier-pwa HTTP api-gateway, api-gateway HTTP dispatch, dispatch READS redis-geo" ||
		edges(paths[8]) != "courier-pwa HTTP api-gateway, api-gateway HTTP tracking, tracking HTTP eta, eta READS redis-geo" {
		t.Errorf("paths = %v", paths)
	}
	if paths, _ := g.Paths("courier-pwa", "redis-geo", "stage", 6, 10); len(paths) != 5 {
		t.Errorf("paths in stage = %d, want 5 (none through eta)", len(paths))
	}
	if paths, _ := g.Paths("courier-pwa", "redis-geo", "", 2, 10); len(paths) != 2 {
		t.Errorf("paths within 2 hops = %d, want 2", len(paths))
	}
	if paths, _ := g.Paths("merchant-portal", "redis-geo", "", 6, 10); len(paths) != 0 {
		t.Errorf("unconnected paths = %d, want 0", len(paths))
	}
	if paths, truncated := g.Paths("courier-pwa", "redis-geo", "", 6, 1); len(paths) != 1 || !truncated {
		t.Errorf("limited paths = %d, truncated %v", len(paths), truncated)
	}
	if paths, _ := g.Paths("redis-geo", "courier-pwa", "", 6, 10); len(paths) != 0 {
		t.Errorf("backwards paths = %d, want 0", len(paths))
	}
}

func uses(list []Use) string {
	var out []string
	for _, u := range list {
		line := fmt.Sprintf("%s %s on %s: %s %s", u.Kind, u.Name, u.On.ID, u.By.ID, u.Role)
		if u.Detail != "" {
			line += " (" + u.Detail + ")"
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func TestUsage(t *testing.T) {
	g := examples(t)
	for _, c := range []struct {
		name, on, env string
		want          string
	}{
		{"orders.delivered", "", "", `topic orders.delivered on kafka-events: orders publishes
topic orders.delivered on kafka-events: event-sink consumes (group event-sink)
topic orders.delivered on kafka-events: loyalty consumes (group loyalty)
topic orders.delivered on kafka-events: payouts consumes (group payouts)`},
		{"NOTIFICATIONS", "rabbit-jobs", "", `exchange notifications on rabbit-jobs: orders publishes (routing keys order.confirmed, order.on-the-way, order.delivered, order.cancelled)
exchange notifications on rabbit-jobs: payouts publishes (routing keys payout.sent)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.push, routing keys order.*)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.email, routing keys order.confirmed, order.cancelled, payout.*)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.sms, routing keys order.on-the-way)`},
		{"loyalty", "pg-core", "", `database loyalty on pg-core: loyalty reads and writes`},
		{"courier:loc:42", "", "", `key courier:loc:* on redis-geo: tracking reads and writes
key courier:loc:* on redis-geo: dispatch reads
key courier:loc:* on redis-geo: eta reads`},
		{"courier:loc:42", "", "stage", `key courier:loc:* on redis-geo: tracking reads and writes
key courier:loc:* on redis-geo: dispatch reads`},
		{"/v1/orders/7", "", "", `endpoint GET /v1/orders/{id} on api-gateway: customer-web calls
endpoint GET /v1/orders/{id} on orders: api-gateway calls`},
		{"POST /v1/orders/7", "", "", ``},
		{"menu-imports", "", "", `queue menu-imports on rabbit-jobs: merchant-bff publishes (through the default exchange)
queue menu-imports on rabbit-jobs: menu-importer consumes`},
		{"", "rabbit-jobs", "", `exchange notifications on rabbit-jobs: orders publishes (routing keys order.confirmed, order.on-the-way, order.delivered, order.cancelled)
exchange notifications on rabbit-jobs: payouts publishes (routing keys payout.sent)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.push, routing keys order.*)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.email, routing keys order.confirmed, order.cancelled, payout.*)
exchange notifications on rabbit-jobs: notifications consumes (through queue notify.sms, routing keys order.on-the-way)
queue menu-imports on rabbit-jobs: merchant-bff publishes (through the default exchange)
queue menu-imports on rabbit-jobs: menu-importer consumes
queue notify.email on rabbit-jobs: notifications consumes (bound to exchange notifications (order.confirmed, order.cancelled, payout.*))
queue notify.push on rabbit-jobs: notifications consumes (bound to exchange notifications (order.*))
queue notify.sms on rabbit-jobs: notifications consumes (bound to exchange notifications (order.on-the-way))`},
		{"nothing", "", "", ``},
	} {
		if got := uses(g.Usage(c.name, c.on, c.env)); got != c.want {
			t.Errorf("Usage(%q, %q, %q) =\n%s\nwant\n%s", c.name, c.on, c.env, got, c.want)
		}
	}
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		kind, declared, query string
		want                  bool
	}{
		{"topic", "orders.created", "Orders.Created", true},
		{"topic", "orders.created", "orders", false},
		{"key", "session:*", "session:abc", true},
		{"key", "session:abc", "session:*", true},
		{"key", "session:?", "session:ab", false},
		{"key", "a.b", "axb", false},
		{"table", "billing.invoices", "invoices", true},
		{"table", "invoices", "billing.invoices", true},
		{"table", "billing.invoices", "sales.invoices", false},
		{"endpoint", "* /v1/orders", "DELETE /v1/orders", true},
		{"endpoint", "GET /v1/orders/{id}", "* /v1/orders/9", true},
		{"endpoint", "GET /v1/orders/{id}", "GET /v1/orders", false},
		{"endpoint", "GET /v1/orders", "/v1/orders/", true},
	} {
		if got := loom.NameMatches(c.kind, c.declared, c.query); got != c.want {
			t.Errorf("matches(%s, %q, %q) = %v, want %v", c.kind, c.declared, c.query, got, c.want)
		}
	}
}

func TestReachFollowsDataFlowsFromTheStartOnly(t *testing.T) {
	g := examples(t)
	var direct []string
	for _, r := range g.Reach("orders", "", true, 5) {
		if r.Via.Type == loom.DataFrom {
			if r.Distance != 1 || r.Via.To != "orders" {
				t.Errorf("flow %s -> %s at distance %d, want only flows into orders, at distance 1", r.Via.From, r.Via.To, r.Distance)
			}
			direct = append(direct, r.Entity.ID)
		}
	}
	// merchant-bff consumes orders' topics too, but is reached first by its HTTP call.
	if got := strings.Join(direct, " "); got != "dispatch event-sink loyalty notifications payments payouts" {
		t.Errorf("readers of what orders publishes = %q", got)
	}

	// Down: payouts depends on orders and payments through their topics,
	// but not on what orders itself consumes.
	var down []string
	for _, r := range g.Reach("payouts", "", false, 1) {
		down = append(down, r.Entity.ID+" "+r.Via.Type)
	}
	if got := strings.Join(down, ", "); got != "orders DATA_FROM, payments DATA_FROM, kafka-events CONSUMES, finance-db READS, rabbit-jobs PUBLISHES" {
		t.Errorf("payouts depends on %s", got)
	}

	// eta runs in prod only, so tracking's data reaches it only there.
	for env, want := range map[string]bool{"prod": true, "stage": false} {
		found := false
		for _, r := range g.Reach("tracking", env, true, 1) {
			found = found || r.Entity.ID == "eta" && r.Via.Type == loom.DataFrom
		}
		if found != want {
			t.Errorf("in %s, eta reads tracking's data: %v, want %v", env, found, want)
		}
	}
}

func TestPathsMayStartWithADataFlow(t *testing.T) {
	g := examples(t)
	paths, _ := g.Paths("payouts", "orders", "", 6, 5)
	if len(paths) == 0 || len(paths[0]) != 1 || paths[0][0].Type != loom.DataFrom {
		t.Fatalf("payouts to orders = %v, want the direct flow first", paths)
	}
	// Only the first edge may be a flow: reporting reads payouts' tables, but
	// payouts' own flows are not followed from there.
	paths, _ = g.Paths("reporting", "orders", "", 6, 20)
	for _, path := range paths {
		for i, edge := range path {
			if i > 0 && edge.Type == loom.DataFrom {
				t.Errorf("path %v follows a flow after its first edge", path)
			}
		}
	}
}

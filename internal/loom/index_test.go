package loom

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

const examplesRoot = "../../examples/Projects"

// sharedInfra declares the targets that test files link to.
const sharedInfra = `loom: 1
entities:
  - kind: redis
    id: cache
  - kind: app
    id: api
  - kind: postgres
    id: db
  - kind: mongodb
    id: docs
  - kind: kafka
    id: bus
  - kind: rabbitmq
    id: mq
`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestExamplesAreValid(t *testing.T) {
	workspace, problems := IndexRoot(examplesRoot)
	if len(problems) > 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	if got := len(workspace.Entities); got != 36 {
		t.Errorf("entities = %d, want 36", got)
	}
	if got := len(workspace.Edges); got != 95 {
		t.Errorf("edges = %d, want 95", got)
	}
	byType := map[string]int{}
	edges := map[string]Edge{}
	for _, edge := range workspace.Edges {
		byType[edge.Type]++
		edges[edge.From+" "+edge.Type+" "+edge.To] = edge
	}
	wantTypes := map[string]int{"HTTP": 27, "READS": 26, "WRITES": 18, "PUBLISHES": 10, "CONSUMES": 14}
	if !maps.Equal(byType, wantTypes) {
		t.Errorf("edges by type = %v, want %v", byType, wantTypes)
	}
	for _, want := range []string{
		"customer-web HTTP api-gateway",                     // web-app to app
		"orders HTTP payments",                              // app to app
		"orders READS orders-db", "orders WRITES orders-db", // readwrite makes both
		"reporting READS finance-db",                                    // read only
		"event-sink WRITES events-lake",                                 // write only
		"orders PUBLISHES kafka-events", "orders CONSUMES kafka-events", // produce and consume
		"merchant-bff PUBLISHES rabbit-jobs", "notifications CONSUMES rabbit-jobs",
		"dispatch HTTP eta", // limited to prod
	} {
		if _, ok := edges[want]; !ok {
			t.Errorf("missing edge %q", want)
		}
	}
	for _, unwanted := range []string{"reporting WRITES finance-db", "event-sink READS events-lake"} {
		if _, ok := edges[unwanted]; ok {
			t.Errorf("unexpected edge %q", unwanted)
		}
	}
	if got := edges["dispatch HTTP eta"].Properties.Env; !slices.Equal(got, []string{"prod"}) {
		t.Errorf("dispatch -> eta env = %v, want [prod]", got)
	}
	if got := edges["api-gateway HTTP orders"].Properties.Endpoints; len(got) != 2 {
		t.Errorf("api-gateway -> orders endpoints = %v, want 2 entries", got)
	}
	if got := edges["orders CONSUMES kafka-events"].Properties.Produce; len(got) != 0 {
		t.Errorf("orders CONSUMES edge keeps produced topics %v", got)
	}
}

func TestProblems(t *testing.T) {
	cases := []struct {
		name string
		file string
		want string
		line int // 0: do not check
	}{
		{"number as text", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    name: 5\n",
			`name must be text, not the number 5: quote it as "5"`, 5},
		{"boolean in a list", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    tags: [beta, true]\n",
			`tags must be text, not the boolean true`, 5},
		{"empty text", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy:\n      - cluster: prod\n        env:\n",
			`env must be text, not empty`, 7},
		{"number as link text", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: api\n        via: 8080\n",
			`via must be text, not the number 8080`, 8},
		{"unknown field", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    langauge: go\n",
			`unknown field "langauge" in entity`, 5},
		{"invalid access", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: redis\n        to: cache\n        access: banana\n",
			`app "svc": invalid access "banana"`, 6},
		{"missing access", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: redis\n        to: cache\n",
			`is missing access`, 6},
		{"negative db", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: redis\n        to: cache\n        access: read\n        db: -1\n",
			`db must be 0 or greater`, 6},
		{"field of another kind", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    mode: cluster\n",
			`field "mode" is not allowed on app`, 3},
		{"links on redis", "loom: 1\nentities:\n  - kind: redis\n    id: other\n    links:\n      - type: http\n        to: api\n",
			`field "links" is not allowed on redis`, 3},
		{"http to redis", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: cache\n",
			`HTTP link must target an app, not redis "cache"`, 6},
		{"redis link to app", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: redis\n        to: api\n        access: read\n",
			`redis link must target a redis, not app "api"`, 6},
		{"redis link on web-app", "loom: 1\nentities:\n  - kind: web-app\n    id: svc\n    links:\n      - type: redis\n        to: cache\n        access: read\n",
			`redis links are only allowed on app, not web-app`, 6},
		{"bad endpoint", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: api\n        endpoints: [\"orders\"]\n",
			`invalid endpoint "orders"`, 6},
		{"missing to", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n",
			`http link is missing to`, 6},
		{"unsupported link type", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: grpc\n        to: api\n",
			`unsupported link type "grpc"`, 6},
		{"duplicate link", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: api\n      - type: http\n        to: api\n",
			`duplicate http link to "api"`, 8},
		{"invalid id", "loom: 1\nentities:\n  - kind: app\n    id: Svc\n",
			`invalid id "Svc"`, 3},
		{"missing id", "loom: 1\nentities:\n  - kind: app\n    name: Service\n",
			`entity is missing id`, 3},
		{"missing kind", "loom: 1\nentities:\n  - id: svc\n",
			`missing kind`, 3},
		{"unsupported kind", "loom: 1\nentities:\n  - kind: kinesis\n    id: svc\n",
			`unsupported kind "kinesis"`, 3},
		{"empty deploy", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy: []\n",
			`deploy must have at least one entry`, 3},
		{"deploy without cluster", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy:\n      - env: prod\n",
			`deploy entry is missing cluster`, 3},
		{"invalid mode", "loom: 1\nentities:\n  - kind: redis\n    id: other\n    mode: fast\n",
			`invalid mode "fast"`, 3},
		{"duplicate tag", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    tags: [a, a]\n",
			`duplicate tag "a"`, 3},
		{"wrong type", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    tags: oops\n",
			`cannot unmarshal`, 5},
		{"link env not deployed", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy:\n      - {cluster: c1, env: prod}\n    links:\n      - type: http\n        to: api\n        env: [stage]\n",
			`env "stage" is not one of its deploy environments (prod)`, 8},
		{"empty link env", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: api\n        env: []\n",
			`env must list at least one environment`, 6},
		{"duplicate link env", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: api\n        env: [prod, prod]\n",
			`duplicate env "prod"`, 6},
		{"target missing in an environment", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy:\n      - {cluster: c1, env: prod}\n      - {cluster: c2, env: stage}\n    links:\n      - type: http\n        to: billing\n  - kind: app\n    id: billing\n    deploy:\n      - {cluster: c1, env: prod}\n",
			`links to "billing" in stage, but billing is not deployed in stage`, 9},
		{"link env target missing", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: billing\n        env: [dev]\n  - kind: app\n    id: billing\n    deploy:\n      - {cluster: c1, env: prod}\n",
			`links to "billing" in dev, but billing is not deployed in dev`, 6},
		{"database missing access", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: postgres\n        to: db\n",
			`postgres link to "db" is missing access`, 6},
		{"tables on mongodb", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: mongodb\n        to: docs\n        access: read\n        tables: [orders]\n",
			`field "tables" is not allowed on mongodb links`, 6},
		{"duplicate table", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: postgres\n        to: db\n        access: read\n        tables: [orders, orders]\n",
			`duplicate name "orders" in tables`, 6},
		{"kafka without direction", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: kafka\n        to: bus\n",
			`must list the topics it produces, consumes, or both`, 6},
		{"group without consume", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: kafka\n        to: bus\n        produce: [orders]\n        group: svc\n",
			`field "group" needs consume`, 6},
		{"queue entry on kafka", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: kafka\n        to: bus\n        consume:\n          - queue: orders\n",
			`consume entries on kafka links are topic names`, 6},
		{"number as topic", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: kafka\n        to: bus\n        consume: [5]\n",
			`consume must be text, not the number 5`, 8},
		{"kafka link to postgres", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: kafka\n        to: db\n        produce: [orders]\n",
			`kafka link must target a kafka, not postgres "db"`, 6},
		{"kafka link on web-app", "loom: 1\nentities:\n  - kind: web-app\n    id: svc\n    links:\n      - type: kafka\n        to: bus\n        produce: [orders]\n",
			`kafka links are only allowed on app, not web-app`, 6},
		{"links on kafka", "loom: 1\nentities:\n  - kind: kafka\n    id: other\n    links:\n      - type: http\n        to: api\n",
			`field "links" is not allowed on kafka`, 3},
		{"rabbitmq without direction", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        vhost: /shop\n",
			`must list what it publishes, consumes, or both`, 6},
		{"topic name on rabbitmq", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        consume: [billing]\n",
			`consume entries on rabbitmq links are queue entries`, 6},
		{"publish without target", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        publish:\n          - routing_keys: [a]\n",
			`publish entry needs exchange`, 6},
		{"publish to exchange and queue", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        publish:\n          - {exchange: orders, queue: emails}\n",
			`publish entry has both exchange and queue`, 6},
		{"routing keys with queue", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        publish:\n          - {queue: emails, routing_keys: [a]}\n",
			`routing_keys needs exchange: the default exchange`, 6},
		{"consume without queue", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        consume:\n          - exchange: orders\n",
			`consume entry is missing queue`, 6},
		{"binding without exchange", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        consume:\n          - {queue: billing, routing_keys: [a]}\n",
			`routing_keys needs exchange: they bind queue "billing"`, 6},
		{"unknown field in consume entry", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        consume:\n          - queue: billing\n            exhcange: orders\n",
			`unknown field "exhcange" in consume entry`, 10},
		{"unknown field in publish entry", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        publish:\n          - exhcange: orders\n",
			`unknown field "exhcange" in publish entry`, 9},
		{"number as queue", "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: rabbitmq\n        to: mq\n        consume:\n          - queue: 5\n",
			`queue must be text, not the number 5`, 9},
		{"wrong version", "loom: 2\nentities:\n  - kind: app\n    id: svc\n",
			`loom must equal 1`, 0},
		{"no entities", "loom: 1\n",
			`entities must not be empty`, 0},
		{"empty file", "",
			`file is empty`, 0},
		{"invalid YAML", "loom: [\n",
			`invalid YAML`, 0},
	}
	codes := map[string]Code{
		"number as text":                   CodeWrongType,
		"boolean in a list":                CodeWrongType,
		"empty text":                       CodeWrongType,
		"number as link text":              CodeWrongType,
		"unknown field":                    CodeUnknownField,
		"invalid access":                   CodeInvalidAccess,
		"missing access":                   CodeInvalidAccess,
		"negative db":                      CodeInvalidDB,
		"field of another kind":            CodeFieldNotAllowed,
		"links on redis":                   CodeFieldNotAllowed,
		"http to redis":                    CodeWrongTargetKind,
		"redis link to app":                CodeWrongTargetKind,
		"redis link on web-app":            CodeLinkNotAllowed,
		"bad endpoint":                     CodeInvalidEndpoint,
		"missing to":                       CodeMissingTarget,
		"unsupported link type":            CodeUnknownLinkType,
		"duplicate link":                   CodeDuplicateLink,
		"invalid id":                       CodeInvalidID,
		"missing id":                       CodeMissingID,
		"missing kind":                     CodeMissingKind,
		"unsupported kind":                 CodeUnknownKind,
		"empty deploy":                     CodeInvalidDeploy,
		"deploy without cluster":           CodeInvalidDeploy,
		"invalid mode":                     CodeInvalidMode,
		"duplicate tag":                    CodeDuplicateTag,
		"wrong type":                       CodeWrongType,
		"link env not deployed":            CodeInvalidEnv,
		"empty link env":                   CodeInvalidEnv,
		"duplicate link env":               CodeInvalidEnv,
		"target missing in an environment": CodeEnvTargetMissing,
		"link env target missing":          CodeEnvTargetMissing,
		"database missing access":          CodeInvalidAccess,
		"tables on mongodb":                CodeFieldNotAllowed,
		"duplicate table":                  CodeInvalidName,
		"kafka without direction":          CodeMissingDirection,
		"group without consume":            CodeFieldNotAllowed,
		"queue entry on kafka":             CodeInvalidConsume,
		"number as topic":                  CodeWrongType,
		"kafka link to postgres":           CodeWrongTargetKind,
		"kafka link on web-app":            CodeLinkNotAllowed,
		"links on kafka":                   CodeFieldNotAllowed,
		"rabbitmq without direction":       CodeMissingDirection,
		"topic name on rabbitmq":           CodeInvalidConsume,
		"publish without target":           CodeInvalidPublish,
		"publish to exchange and queue":    CodeInvalidPublish,
		"routing keys with queue":          CodeInvalidPublish,
		"consume without queue":            CodeInvalidConsume,
		"binding without exchange":         CodeInvalidConsume,
		"unknown field in consume entry":   CodeUnknownField,
		"unknown field in publish entry":   CodeUnknownField,
		"number as queue":                  CodeWrongType,
		"wrong version":                    CodeWrongVersion,
		"no entities":                      CodeNoEntities,
		"empty file":                       CodeEmptyFile,
		"invalid YAML":                     CodeYAMLSyntax,
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := writeFiles(t, map[string]string{"infra.loom": sharedInfra, "svc/.loom": c.file})
			_, problems := IndexRoot(root)
			for _, problem := range problems {
				if !strings.HasSuffix(problem.Path, filepath.Join("svc", ".loom")) || !strings.Contains(problem.String(), c.want) {
					continue
				}
				if want, ok := codes[c.name]; !ok || problem.Code != want {
					t.Errorf("code = %q, want %q (%s)", problem.Code, want, problem)
				}
				if problem.Warning {
					t.Errorf("%q is a warning, want an error", problem)
				}
				if c.line > 0 && problem.Line != c.line {
					t.Errorf("line = %d, want %d (%s)", problem.Line, c.line, problem)
				}
				return
			}
			t.Errorf("no problem containing %q in svc/.loom; got %v", c.want, problems)
		})
	}
}

func TestDuplicateIDNamesBothFiles(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"infra.loom": sharedInfra,
		"svc/.loom":  "loom: 1\nentities:\n  - kind: app\n    id: api\n",
	})
	resolved, err := ResolveRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	_, problems := IndexRoot(root)
	if len(problems) != 1 {
		t.Fatalf("problems = %v, want exactly one", problems)
	}
	got := problems[0].String()
	first := filepath.Join(resolved, "infra.loom") + ":5"
	second := filepath.Join(resolved, "svc", ".loom") + ":3"
	if !strings.Contains(got, first) || !strings.HasPrefix(got, second) {
		t.Errorf("problem = %q, want it to name %s and %s", got, second, first)
	}
}

func TestDanglingTargetsArePlaceholders(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"svc/.loom": "loom: 1\nentities:\n  - kind: app\n    id: svc\n    deploy:\n      - {cluster: c1, env: prod}\n    links:\n" +
			"      - type: http\n        to: ghost\n      - type: redis\n        to: ghost-cache\n        access: readwrite\n",
		"web/.loom": "loom: 1\nentities:\n  - kind: web-app\n    id: web\n    links:\n      - type: http\n        to: ghost\n",
	})
	workspace, problems := IndexRoot(root)
	if CountErrors(problems) > 0 {
		t.Fatalf("dangling links must not be errors: %v", problems)
	}
	if len(problems) != 3 {
		t.Fatalf("problems = %v, want one warning per dangling link", problems)
	}
	if !problems[0].Warning || problems[0].Line != 8 || problems[0].Code != CodeDanglingLink || !strings.Contains(problems[0].Message, `links to dangling id "ghost"`) {
		t.Errorf("problem = %+v", problems[0])
	}
	for id, kind := range map[string]string{"ghost": "app", "ghost-cache": "redis"} {
		placeholder := workspace.Entities[id]
		if !placeholder.Dangling || placeholder.Kind != kind {
			t.Errorf("%s = %+v, want a dangling %s", id, placeholder, kind)
		}
	}
	if workspace.Dangling() != 2 || len(workspace.Edges) != 4 {
		t.Errorf("dangling = %d, edges = %+v", workspace.Dangling(), workspace.Edges)
	}

	conflict := writeFiles(t, map[string]string{
		"svc/.loom": "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: http\n        to: ghost\n      - type: redis\n        to: ghost\n        access: read\n",
	})
	_, problems = IndexRoot(conflict)
	if CountErrors(problems) != 1 || problems[1].Code != CodeDanglingConflict || !strings.Contains(problems[1].Message, `links to dangling id "ghost" as a redis, but another link uses it as an app`) {
		t.Errorf("problems = %v, want a kind conflict error", problems)
	}
}

func TestReadwriteCreatesBothEdges(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"infra.loom": sharedInfra,
		"svc/.loom":  "loom: 1\nentities:\n  - kind: app\n    id: svc\n    links:\n      - type: redis\n        to: cache\n        access: readwrite\n        db: 2\n",
	})
	workspace, problems := IndexRoot(root)
	if len(problems) > 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	if len(workspace.Edges) != 2 {
		t.Fatalf("edges = %+v, want 2", workspace.Edges)
	}
	writes, reads := workspace.Edges[0], workspace.Edges[1]
	if writes.From != "svc" || writes.Type != "WRITES" || writes.To != "cache" ||
		reads.From != "svc" || reads.Type != "READS" || reads.To != "cache" {
		t.Errorf("edges = %+v", workspace.Edges)
	}
	if writes.Properties.DB == nil || *writes.Properties.DB != 2 {
		t.Errorf("db not kept: %+v", writes.Properties)
	}
}

// Messaging links create a PUBLISHES and a CONSUMES edge, each with only
// the details of its direction. Databases create READS and WRITES like Redis.
func TestMessagingAndDatabaseEdges(t *testing.T) {
	root := writeFiles(t, map[string]string{"infra.loom": sharedInfra, "svc/.loom": `loom: 1
entities:
  - kind: app
    id: svc
    links:
      - type: kafka
        to: bus
        produce: [orders.created]
        consume: [payments.settled]
        group: svc
      - type: rabbitmq
        to: mq
        vhost: /shop
        publish:
          - exchange: orders
            routing_keys: [order.created]
        consume:
          - queue: svc.refunds
            exchange: payments
            routing_keys: ["refund.*"]
      - type: postgres
        to: db
        access: readwrite
        database: orders
        tables: [orders]
`})
	workspace, problems := IndexRoot(root)
	if len(problems) > 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	edges := map[string]LinkProperties{}
	for _, edge := range workspace.Edges {
		edges[edge.Type+" "+edge.To] = edge.Properties
	}
	if got := strings.Join(slices.Sorted(maps.Keys(edges)), ", "); got != "CONSUMES bus, CONSUMES mq, PUBLISHES bus, PUBLISHES mq, READS db, WRITES db" {
		t.Fatalf("edges = %s", got)
	}
	if p := edges["PUBLISHES bus"]; !slices.Equal(p.Produce, []string{"orders.created"}) || p.Consume != nil || p.Group != "" {
		t.Errorf("PUBLISHES bus = %+v, want only produce", p)
	}
	if p := edges["CONSUMES bus"]; p.Produce != nil || len(p.Consume) != 1 || p.Consume[0].Topic != "payments.settled" || p.Group != "svc" {
		t.Errorf("CONSUMES bus = %+v, want consume and group", p)
	}
	if p := edges["CONSUMES mq"]; p.Publish != nil || len(p.Consume) != 1 || p.Consume[0].Exchange != "payments" || p.VHost != "/shop" {
		t.Errorf("CONSUMES mq = %+v, want the queue entry and vhost", p)
	}
	if p := edges["READS db"]; p.Database != "orders" || !slices.Equal(p.Tables, []string{"orders"}) {
		t.Errorf("READS db = %+v", p)
	}

	// Topics are strings and queue entries objects, in JSON as in YAML.
	data, err := json.Marshal(edges["CONSUMES bus"].Consume)
	if err != nil || string(data) != `["payments.settled"]` {
		t.Errorf("topic JSON = %s, %v", data, err)
	}
	data, _ = json.Marshal(edges["CONSUMES mq"].Consume)
	if string(data) != `[{"queue":"svc.refunds","exchange":"payments","routing_keys":["refund.*"]}]` {
		t.Errorf("queue JSON = %s", data)
	}
	var back []Consumer
	if err := json.Unmarshal([]byte(`["a",{"queue":"q"}]`), &back); err != nil || back[0].Topic != "a" || back[1].Queue != "q" {
		t.Errorf("JSON round trip = %+v, %v", back, err)
	}
}

func TestDanglingTargetKindFollowsTheLinkType(t *testing.T) {
	root := writeFiles(t, map[string]string{"svc/.loom": `loom: 1
entities:
  - kind: app
    id: svc
    links:
      - {type: kafka, to: events, produce: [a]}
      - {type: mongodb, to: store, access: read}
`})
	workspace, _ := IndexRoot(root)
	if kind := workspace.Entities["events"].Kind; kind != "kafka" {
		t.Errorf("events kind = %q, want kafka", kind)
	}
	if kind := workspace.Entities["store"].Kind; kind != "mongodb" {
		t.Errorf("store kind = %q, want mongodb", kind)
	}
}

func TestEnvironments(t *testing.T) {
	prodAndStage := Entity{Deploy: []Deploy{{Cluster: "a", Env: "stage"}, {Cluster: "b", Env: "prod"}, {Cluster: "c", Env: "prod"}}}
	if envs, all := prodAndStage.Environments(); all || strings.Join(envs, ",") != "prod,stage" {
		t.Errorf("Environments = %v, %v; want [prod stage], false", envs, all)
	}
	for _, everywhere := range []Entity{{}, {Deploy: []Deploy{{Cluster: "a", Env: "prod"}, {Cluster: "b"}}}} {
		if _, all := everywhere.Environments(); !all || !everywhere.InEnvironment("dev") {
			t.Errorf("%+v: want present in every environment", everywhere)
		}
	}

	prodOnly := Entity{Deploy: []Deploy{{Cluster: "a", Env: "prod"}}}
	cases := []struct {
		source, target Entity
		linkEnv        []string
		env            string
		want           bool
	}{
		{prodAndStage, prodAndStage, nil, "stage", true},
		{prodAndStage, prodOnly, nil, "stage", false},                  // target not in stage
		{prodAndStage, prodAndStage, []string{"prod"}, "stage", false}, // link limited to prod
		{prodOnly, prodAndStage, nil, "stage", false},                  // source not in stage
		{Entity{}, Entity{}, nil, "dev", true},
	}
	for i, c := range cases {
		if got := EdgeApplies(c.source, c.target, c.linkEnv, c.env); got != c.want {
			t.Errorf("case %d: EdgeApplies = %v, want %v", i, got, c.want)
		}
	}
}

func TestNoFilesIsAnError(t *testing.T) {
	_, problems := IndexRoot(t.TempDir())
	if CountErrors(problems) != 1 || !strings.Contains(problems[0].Message, "no .loom or infra.loom files found") {
		t.Errorf("problems = %v", problems)
	}
}

func TestMissingRootIsAnError(t *testing.T) {
	_, problems := IndexRoot(filepath.Join(t.TempDir(), "missing"))
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "does not exist") {
		t.Errorf("problems = %v", problems)
	}
}

func TestSymlinkedRootIsFollowed(t *testing.T) {
	target, err := filepath.Abs(examplesRoot)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	workspace, problems := IndexRoot(link)
	if len(problems) > 0 || len(workspace.Entities) != 36 {
		t.Errorf("entities = %d, problems = %v", len(workspace.Entities), problems)
	}
}

func TestUnreadableDirectoryIsAWarning(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any directory")
	}
	root := writeFiles(t, map[string]string{"infra.loom": sharedInfra})
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	workspace, problems := IndexRoot(root)
	if len(problems) != 1 || !problems[0].Warning || CountErrors(problems) != 0 {
		t.Fatalf("problems = %v, want one warning", problems)
	}
	if len(workspace.Entities) != 6 {
		t.Errorf("entities = %d, want 6", len(workspace.Entities))
	}
}

func app(id string) string { return "loom: 1\nentities:\n  - kind: app\n    id: " + id + "\n" }

func entityIDs(workspace *Workspace) string {
	var ids []string
	for id := range workspace.Entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, " ")
}

func TestHiddenDependencyAndBuildDirectoriesAreSkipped(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"svc/.loom":                   app("svc"),
		"svc/node_modules/lib/.loom":  app("from-node-modules"),
		"svc/vendor/lib/.loom":        app("from-vendor"),
		"svc/build/.loom":             app("from-build"),
		"svc/.venv/lib/.loom":         app("from-hidden"),
		"svc/target/classes/.loom":    app("from-target"),
		"svc/__pycache__/x/.loom":     app("from-pycache"),
		"svc/dist/infra.loom":         app("from-dist"),
		"svc/builds/.loom":            app("builds-is-not-build"),
		".hidden-root-child/.loom":    app("hidden-child"),
		"svc/deploy/staging/.loom.md": "not a .loom file",
	})
	workspace, problems := IndexRoot(root)
	if len(problems) > 0 {
		t.Fatalf("problems = %v", problems)
	}
	if got := entityIDs(workspace); got != "builds-is-not-build svc" {
		t.Errorf("entities = %q", got)
	}
}

func TestLoomIgnore(t *testing.T) {
	root := writeFiles(t, map[string]string{
		".loomignore":              "# comment\n\nlegacy\nold/svc/\n*.draft\n!keep\n[bad\n",
		"app/.loom":                app("app"),
		"legacy/.loom":             app("legacy"),
		"app/legacy/.loom":         app("nested-legacy"),
		"old/svc/.loom":            app("old-svc"),
		"old/other/.loom":          app("old-other"),
		"svc/old/svc/.loom":        app("not-anchored-here"),
		"x.draft/.loom":            app("draft"),
		"app/.loomignore":          "drafts/\n",
		"app/drafts/.loom":         app("app-draft"),
		"other/drafts/.loom":       app("other-draft"),
		"ignored-file/.loom":       app("ignored-file"),
		"ignored-file/.loomignore": ".loom\n",
	})
	workspace, problems := IndexRoot(root)
	if got := entityIDs(workspace); got != "app not-anchored-here old-other other-draft" {
		t.Errorf("entities = %q", got)
	}
	if len(problems) != 2 || CountErrors(problems) != 0 ||
		problems[0].Line != 6 || !strings.Contains(problems[0].Message, "negation (!) is not supported") ||
		problems[1].Line != 7 || !strings.Contains(problems[1].Message, `invalid pattern "[bad"`) {
		t.Errorf("problems = %v, want warnings for lines 6 and 7", problems)
	}
}

func TestSymlinksOutsideTheRootAreNotRead(t *testing.T) {
	outside := writeFiles(t, map[string]string{"secret/.loom": app("outside"), "secret/.loomignore": "svc\n"})
	root := writeFiles(t, map[string]string{"svc/.loom": app("svc"), "shared/real.yaml": app("shared")})
	for link, target := range map[string]string{
		"leak/.loom":        filepath.Join(outside, "secret", ".loom"),
		".loomignore":       filepath.Join(outside, "secret", ".loomignore"),
		"shared/infra.loom": filepath.Join(root, "shared", "real.yaml"), // inside the root: allowed
		"broken/.loom":      filepath.Join(root, "missing"),
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skip("symbolic links not supported:", err)
		}
	}
	workspace, problems := IndexRoot(root)
	if got := entityIDs(workspace); got != "shared svc" {
		t.Errorf("entities = %q, want the in-root link and svc only", got)
	}
	var skipped []string
	for _, p := range problems {
		rel, _ := filepath.Rel(workspace.Root, p.Path)
		skipped = append(skipped, rel+": "+p.Message)
	}
	sort.Strings(skipped)
	want := ".loomignore: skipped: symbolic link to a file outside the root|" +
		"broken/.loom: skipped: broken symbolic link|" +
		"leak/.loom: skipped: symbolic link to a file outside the root"
	if got := strings.Join(skipped, "|"); got != want || CountErrors(problems) != 0 {
		t.Errorf("problems:\n%s\nwant:\n%s", got, want)
	}
}

func TestOversizedFileIsAnError(t *testing.T) {
	root := writeFiles(t, map[string]string{"svc/.loom": app("svc") + "#" + strings.Repeat("x", MaxFileSize) + "\n"})
	_, problems := IndexRoot(root)
	if CountErrors(problems) != 1 || problems[0].Code != CodeReadFailed || !strings.Contains(problems[0].Message, "limited to") {
		t.Errorf("problems = %v", problems)
	}
}

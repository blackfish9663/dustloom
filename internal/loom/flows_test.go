package loom

import (
	"fmt"
	"strings"
	"testing"
)

// flowLines indexes files and returns its flows as "reader<-writer via server: names [envs]".
func flowLines(t *testing.T, files map[string]string) string {
	t.Helper()
	workspace, problems := IndexRoot(writeFiles(t, files))
	if CountErrors(problems) > 0 {
		t.Fatal(problems)
	}
	var lines []string
	for _, flow := range Flows(workspace) {
		line := fmt.Sprintf("%s<-%s via %s: %s", flow.From, flow.To, flow.Properties.Via, strings.Join(FlowNames(flow.Properties), ","))
		if flow.Properties.Env != nil {
			line += " " + fmt.Sprint(flow.Properties.Env)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestFlowsKafka(t *testing.T) {
	got := flowLines(t, map[string]string{"infra.loom": sharedInfra, "svc/.loom": `loom: 1
entities:
  - kind: app
    id: orders
    links:
      - { type: kafka, to: bus, produce: [orders.placed, Orders.Paid], consume: [orders.placed] }
  - kind: app
    id: billing
    links:
      - { type: kafka, to: bus, consume: [orders.paid, orders.placed, refunds], group: billing }
  - kind: app
    id: audit
    links:
      - { type: kafka, to: bus, consume: [refunds] }
`})
	// Topic names compare without case; an app does not depend on itself;
	// a topic nobody produces makes no flow.
	if want := "billing<-orders via bus: orders.paid,orders.placed"; got != want {
		t.Errorf("flows =\n%s\nwant\n%s", got, want)
	}
}

func TestFlowsRabbitMQ(t *testing.T) {
	got := flowLines(t, map[string]string{"infra.loom": sharedInfra, "svc/.loom": `loom: 1
entities:
  - kind: app
    id: shop
    links:
      - type: rabbitmq
        to: mq
        publish:
          - { exchange: events, routing_keys: [order.created.eu] }
          - { queue: emails }
  - kind: app
    id: fanout
    links:
      - type: rabbitmq
        to: mq
        publish: [{ exchange: broadcast }]
  - kind: app
    id: worker
    links:
      - type: rabbitmq
        to: mq
        consume:
          - { queue: w.orders, exchange: events, routing_keys: ["order.#"] }
          - { queue: w.refunds, exchange: events, routing_keys: ["refund.*"] }
          - { queue: emails }
          - { queue: w.all, exchange: broadcast, routing_keys: [anything] }
  - kind: app
    id: other-vhost
    links:
      - type: rabbitmq
        to: mq
        vhost: /other
        consume: [{ queue: emails }]
`})
	// order.# matches order.created.eu, refund.* does not; a queue on the
	// default exchange matches by name; an exchange without routing keys
	// (fanout) reaches every bound queue; another vhost is another broker.
	want := "worker<-fanout via mq: queue w.all\n" +
		"worker<-shop via mq: queue w.orders,queue emails"
	if got != want {
		t.Errorf("flows =\n%s\nwant\n%s", got, want)
	}
}

func TestFlowsDataStores(t *testing.T) {
	got := flowLines(t, map[string]string{"infra.loom": sharedInfra, "svc/.loom": `loom: 1
entities:
  - kind: app
    id: writer
    links:
      - { type: postgres, to: db, access: readwrite, database: shop, tables: [public.orders, items] }
      - { type: redis, to: cache, access: write, db: 1, keys: ["order:*"] }
      - { type: mongodb, to: docs, access: write, collections: [events] }
  - kind: app
    id: reader
    links:
      - { type: postgres, to: db, access: read, database: shop, tables: [orders, prices] }
      - { type: redis, to: cache, access: read, db: 1, keys: ["order:{id}", "order:42"] }
      - { type: mongodb, to: docs, access: read, collections: [Events] }
  - kind: app
    id: elsewhere
    links:
      - { type: postgres, to: db, access: read, database: billing, tables: [orders] }
      - { type: redis, to: cache, access: read, db: 2, keys: ["order:*"] }
`})
	// A table matches with or without its schema, a key pattern matches a
	// concrete key, and another database or Redis db is other data.
	want := "reader<-writer via cache: order:{id},order:42\n" +
		"reader<-writer via db: orders\n" +
		"reader<-writer via docs: Events"
	if got != want {
		t.Errorf("flows =\n%s\nwant\n%s", got, want)
	}
}

func TestFlowsEnvironments(t *testing.T) {
	got := flowLines(t, map[string]string{"infra.loom": `loom: 1
entities:
  - kind: kafka
    id: bus
`, "svc/.loom": `loom: 1
entities:
  - kind: app
    id: producer
    deploy: [{ cluster: a, env: prod }, { cluster: b, env: stage }, { cluster: c, env: dev }]
    links:
      - { type: kafka, to: bus, produce: [t], env: [prod, stage] }
  - kind: app
    id: everywhere
    links:
      - { type: kafka, to: bus, consume: [t] }
  - kind: app
    id: stage-only
    deploy: [{ cluster: b, env: stage }]
    links:
      - { type: kafka, to: bus, consume: [t] }
  - kind: app
    id: dev-only
    deploy: [{ cluster: c, env: dev }]
    links:
      - { type: kafka, to: bus, consume: [t] }
`})
	// The producer publishes t in prod and stage only, so there is no flow
	// in dev, and none at all to dev-only.
	want := "everywhere<-producer via bus: t [prod stage]\n" +
		"stage-only<-producer via bus: t [stage]"
	if got != want {
		t.Errorf("flows =\n%s\nwant\n%s", got, want)
	}
}

func TestTopicMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, key string
		want         bool
	}{
		{"order.created", "order.created", true},
		{"order.*", "order.created", true},
		{"order.*", "order.created.eu", false},
		{"order.#", "order", true},
		{"order.#", "order.created.eu", true},
		{"#", "anything.at.all", true},
		{"#.eu", "order.created.eu", true},
		{"*.created", "order.paid", false},
	} {
		if got := topicMatch(c.pattern, c.key); got != c.want {
			t.Errorf("topicMatch(%q, %q) = %v, want %v", c.pattern, c.key, got, c.want)
		}
	}
}

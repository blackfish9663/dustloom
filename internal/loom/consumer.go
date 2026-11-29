package loom

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// consumerFields are the keys of a queue consume entry.
var consumerFields = []string{"queue", "exchange", "routing_keys"}

// UnmarshalYAML reads a topic name (text) or a queue entry (mapping). Unknown
// keys and values that are not text are reported as type errors, so decoding
// continues and the indexer reports them like any other field.
func (c *Consumer) UnmarshalYAML(node *yaml.Node) error {
	fail := func(format string, args ...any) error {
		return &yaml.TypeError{Errors: []string{fmt.Sprintf("line %d: ", node.Line) + fmt.Sprintf(format, args...)}}
	}
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag != "!!str" {
			return fail("%s", notTextMessage("consume", node))
		}
		c.Topic = node.Value
		return nil
	case yaml.MappingNode:
		var errors []string
		for i := 0; i+1 < len(node.Content); i += 2 {
			if key := node.Content[i]; !oneOf(key.Value, consumerFields...) {
				errors = append(errors, fmt.Sprintf("line %d: field %s not found in type loom.Consumer", key.Line, key.Value))
			}
		}
		type plain Consumer // without this method, to avoid recursion
		if err := node.Decode((*plain)(c)); err != nil {
			typeErr, ok := err.(*yaml.TypeError)
			if !ok {
				return err
			}
			errors = append(errors, typeErr.Errors...)
		}
		if len(errors) > 0 {
			return &yaml.TypeError{Errors: errors}
		}
		return nil
	}
	return fail("consume entries must be topic names or queue entries such as {queue: billing}")
}

// MarshalJSON writes a topic as a string and a queue entry as an object, as
// in the .loom file.
func (c Consumer) MarshalJSON() ([]byte, error) {
	if c.Topic != "" {
		return json.Marshal(c.Topic)
	}
	type plain Consumer
	return json.Marshal(plain(c))
}

// UnmarshalJSON reads what MarshalJSON writes.
func (c *Consumer) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &c.Topic)
	}
	type plain Consumer
	return json.Unmarshal(data, (*plain)(c))
}

// queueEntry reports whether the entry is a queue entry rather than a topic.
func (c Consumer) queueEntry() bool {
	return c.Queue != "" || c.Exchange != "" || c.RoutingKeys != nil
}

package loom

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The JSON Schema (for editors) and the Go rules (for the CLI) describe the
// same format. These tests fail when one changes without the other.

func loadSchema(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "loom.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

// at walks a decoded JSON document by keys.
func at(t *testing.T, node any, keys ...string) any {
	t.Helper()
	for _, key := range keys {
		object, ok := node.(map[string]any)
		if !ok || object[key] == nil {
			t.Fatalf("schema has no %s", strings.Join(keys, "."))
		}
		node = object[key]
	}
	return node
}

func keysOf(t *testing.T, node any) []string {
	t.Helper()
	var keys []string
	for key := range node.(map[string]any) {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// stringsOf returns the strings of a JSON array, or with key, the key of each
// object in it.
func stringsOf(node any, key ...string) []string {
	var values []string
	for _, value := range node.([]any) {
		if len(key) > 0 {
			value = value.(map[string]any)[key[0]]
		}
		values = append(values, value.(string))
	}
	sort.Strings(values)
	return values
}

func yamlKeys(t reflect.Type) []string {
	var keys []string
	for _, field := range reflect.VisibleFields(t) {
		if key := yamlKey(field); !field.Anonymous && key != "-" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// refs returns the schema references of link types, sorted.
func refs(linkTypes []string) []string {
	var result []string
	for _, linkType := range linkTypes {
		result = append(result, "#/$defs/link_"+linkType)
	}
	sort.Strings(result)
	return result
}

func without(all []string, removed []string) []string {
	var kept []string
	for _, value := range all {
		if !oneOf(value, removed...) {
			kept = append(kept, value)
		}
	}
	return kept
}

// filled returns a value of type T with every field set.
func filled[T any]() T {
	var value T
	v := reflect.ValueOf(&value).Elem()
	for _, structField := range reflect.VisibleFields(v.Type()) {
		field := v.FieldByIndex(structField.Index)
		switch field.Kind() {
		case reflect.String:
			field.SetString("x")
		case reflect.Slice:
			field.Set(reflect.MakeSlice(field.Type(), 0, 0))
		case reflect.Pointer:
			field.Set(reflect.New(field.Type().Elem()))
		}
	}
	return value
}

func TestSchemaMatchesGo(t *testing.T) {
	schema := loadSchema(t)
	defs := at(t, schema, "$defs")

	same := func(what string, schemaValues, goValues []string) {
		t.Helper()
		if !reflect.DeepEqual(schemaValues, goValues) {
			t.Errorf("%s: schema has %v, Go has %v", what, schemaValues, goValues)
		}
	}

	same("file fields", keysOf(t, at(t, schema, "properties")), yamlKeys(reflect.TypeFor[File]()))
	same("deploy fields", keysOf(t, at(t, defs, "deploy", "items", "properties")), yamlKeys(reflect.TypeFor[Deploy]()))

	kinds := stringsOf(at(t, defs, "entity", "properties", "kind", "enum"))
	same("kinds", kinds, slices.Sorted(slices.Values(kinds)))
	for _, kind := range kinds {
		entity := filled[Entity]()
		entity.Kind = kind
		allowed := without(yamlKeys(reflect.TypeFor[Entity]()), fieldsOfOtherKinds(entity))
		same(kind+" fields", stringsOf(at(t, defs, strings.ReplaceAll(kind, "-", "_"), "propertyNames", "enum")), allowed)
	}

	same("link types", stringsOf(at(t, defs, "app", "properties", "links", "items", "oneOf"), "$ref"),
		refs(linkTypeNames))
	same("web-app link types", []string{at(t, defs, "web_app", "properties", "links", "items", "$ref").(string)},
		refs([]string{"http"}))
	notAllowed := regexp.MustCompile(`^field "(\w+)" is not allowed on \w+ links$`)
	for _, linkType := range linkTypeNames {
		link := filled[Link]()
		link.Type = linkType
		var rejected []string
		validateLink(Entity{Kind: "app"}, link, func(code Code, format string, args ...any) {
			if match := notAllowed.FindStringSubmatch(fmt.Sprintf(format, args...)); code == CodeFieldNotAllowed && match != nil {
				rejected = append(rejected, match[1])
			}
		})
		same(linkType+" link fields", keysOf(t, at(t, defs, "link_"+linkType, "properties")),
			without(yamlKeys(reflect.TypeFor[Link]()), rejected))
		if target := at(t, defs, "link_"+linkType, "properties", "to", "description"); !strings.Contains(target.(string), linkTypes[linkType].target) {
			t.Errorf("%s link: schema says the target is %q, Go says %s", linkType, target, linkTypes[linkType].target)
		}
	}
	same("publish entry fields", keysOf(t, at(t, defs, "link_rabbitmq", "properties", "publish", "items", "properties")),
		yamlKeys(reflect.TypeFor[Publish]()))
	same("consume entry fields", keysOf(t, at(t, defs, "link_rabbitmq", "properties", "consume", "items", "properties")),
		slices.Sorted(slices.Values(consumerFields)))
	same("consume entry Go fields", yamlKeys(reflect.TypeFor[Consumer]()),
		slices.Sorted(slices.Values(consumerFields)))

	for _, mode := range stringsOf(at(t, defs, "redis", "properties", "mode", "enum")) {
		d := &declaration{entity: Entity{Kind: "redis", ID: "cache", Mode: mode}}
		if problems, _ := validateEntity(d); len(problems) > 0 {
			t.Errorf("mode %q is in the schema but rejected by Go: %v", mode, problems)
		}
	}
	for _, linkType := range []string{"redis", "postgres", "mysql", "mongodb"} {
		for _, access := range stringsOf(at(t, defs, "link_"+linkType, "properties", "access", "enum")) {
			link := Link{Type: linkType, To: "store"}
			link.Access = access
			validateLink(Entity{Kind: "app"}, link, func(code Code, format string, args ...any) {
				t.Errorf("%s access %q is in the schema but rejected by Go: "+format, append([]any{linkType, access}, args...)...)
			})
		}
	}

	if pattern := at(t, defs, "id", "pattern"); pattern != idPattern.String() {
		t.Errorf("id pattern: schema has %v, Go has %v", pattern, idPattern)
	}
	if length := at(t, defs, "id", "maxLength"); length != float64(maxIDLength) {
		t.Errorf("id maxLength: schema has %v, Go has %d", length, maxIDLength)
	}
	if pattern := at(t, defs, "link_http", "properties", "endpoints", "items", "pattern"); pattern != endpointPattern.String() {
		t.Errorf("endpoint pattern: schema has %v, Go has %v", pattern, endpointPattern)
	}
}

// TestExamplesUseEveryField keeps the examples a complete demo of the format.
func TestExamplesUseEveryField(t *testing.T) {
	schema := loadSchema(t)
	declared := map[string]bool{}
	var collectSchema func(node any)
	collectSchema = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if properties, ok := value["properties"].(map[string]any); ok {
				for name := range properties {
					declared[name] = true
				}
			}
			for _, child := range value {
				collectSchema(child)
			}
		case []any:
			for _, child := range value {
				collectSchema(child)
			}
		}
	}
	collectSchema(schema)

	used := map[string]bool{}
	var collectYAML func(node *yaml.Node)
	collectYAML = func(node *yaml.Node) {
		if node.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(node.Content); i += 2 {
				used[node.Content[i].Value] = true
			}
		}
		for _, child := range node.Content {
			collectYAML(child)
		}
	}
	paths, _ := discover(examplesRoot)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document yaml.Node
		if err := yaml.Unmarshal(data, &document); err != nil {
			t.Fatal(err)
		}
		collectYAML(&document)
	}

	var missing []string
	for name := range declared {
		if !used[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no example uses %v; add them to examples/Projects", missing)
	}
}

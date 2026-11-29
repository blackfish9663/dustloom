package loom

import (
	"encoding/json"
	"testing"
)

func TestCompare(t *testing.T) {
	before, problems := IndexRoot(writeFiles(t, map[string]string{
		"infra.loom": sharedInfra,
		"svc/.loom": "loom: 1\nentities:\n  - kind: app\n    id: svc\n    owner: team-a\n    links:\n" +
			"      - type: http\n        to: api\n        endpoints: [\"GET /a\"]\n      - type: redis\n        to: cache\n        access: read\n",
		"old/.loom": app("old"),
	}))
	if CountErrors(problems) > 0 {
		t.Fatal(problems)
	}
	after, problems := IndexRoot(writeFiles(t, map[string]string{
		// moved to another file and line: not a change by itself
		"shared/infra.loom": "# moved\n" + sharedInfra,
		"svc/.loom": "loom: 1\nentities:\n  - kind: app\n    id: svc\n    owner: team-b\n    tags: [x]\n    links:\n" +
			"      - type: http\n        to: api\n        endpoints: [\"GET /b\"]\n      - type: redis\n        to: cache\n        access: readwrite\n",
		"new/.loom": app("new"),
	}))
	if CountErrors(problems) > 0 {
		t.Fatal(problems)
	}

	diff := Compare(before, after)
	got, _ := json.Marshal(diff)
	want := `{"entities":[` +
		`{"change":"added","kind":"app","id":"new"},` +
		`{"change":"removed","kind":"app","id":"old"},` +
		`{"change":"changed","kind":"app","id":"svc","fields":["owner","tags"]}],` +
		`"edges":[` +
		`{"change":"changed","from":"svc","type":"HTTP","to":"api","fields":["endpoints"]},` +
		`{"change":"changed","from":"svc","type":"READS","to":"cache","fields":["access"]},` +
		`{"change":"added","from":"svc","type":"WRITES","to":"cache"}]}`
	if string(got) != want {
		t.Errorf("diff =\n%s\nwant\n%s", got, want)
	}
	if !Compare(after, after).Empty() {
		t.Error("a graph differs from itself")
	}
}

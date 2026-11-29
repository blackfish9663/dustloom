package loom

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
)

// Change kinds reported by Compare.
const (
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
)

// EntityChange is an entity that was added, removed, or changed.
type EntityChange struct {
	Change string   `json:"change"`
	Kind   string   `json:"kind"`
	ID     string   `json:"id"`
	Fields []string `json:"fields,omitempty"` // for changed: the fields that differ
}

// EdgeChange is an edge that was added, removed, or changed.
type EdgeChange struct {
	Change string   `json:"change"`
	From   string   `json:"from"`
	Type   string   `json:"type"`
	To     string   `json:"to"`
	Fields []string `json:"fields,omitempty"` // for changed: the link properties that differ
}

// Diff is the difference between two graphs.
type Diff struct {
	Entities []EntityChange `json:"entities"`
	Edges    []EdgeChange   `json:"edges"`
}

// Empty reports whether the graphs are the same.
func (d Diff) Empty() bool { return len(d.Entities) == 0 && len(d.Edges) == 0 }

// Compare returns what changed from before to after. Only declared content
// counts: moving a declaration to another line or file is not a change. An
// entity whose kind changed is reported as removed and added. Link changes are
// reported as edge changes, not as a changed "links" field.
func Compare(before, after *Workspace) Diff {
	diff := Diff{Entities: []EntityChange{}, Edges: []EdgeChange{}}
	key := func(e Entity) string { return e.Kind + ":" + e.ID }
	old, current := map[string]Entity{}, map[string]Entity{}
	for _, e := range before.Entities {
		old[key(e)] = e
	}
	for _, e := range after.Entities {
		current[key(e)] = e
	}
	for k, e := range old {
		if _, ok := current[k]; !ok {
			diff.Entities = append(diff.Entities, EntityChange{Change: Removed, Kind: e.Kind, ID: e.ID})
		}
	}
	for k, e := range current {
		previous, ok := old[k]
		switch {
		case !ok:
			diff.Entities = append(diff.Entities, EntityChange{Change: Added, Kind: e.Kind, ID: e.ID})
		default:
			previous.Links, e.Links = nil, nil
			if fields := changedFields(previous, e); len(fields) > 0 {
				diff.Entities = append(diff.Entities, EntityChange{Change: Changed, Kind: e.Kind, ID: e.ID, Fields: fields})
			}
		}
	}
	slices.SortFunc(diff.Entities, func(a, b EntityChange) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	})

	edgeKey := func(e Edge) string { return e.From + "\x00" + e.Type + "\x00" + e.To }
	oldEdges, currentEdges := map[string]Edge{}, map[string]Edge{}
	for _, e := range before.Edges {
		oldEdges[edgeKey(e)] = e
	}
	for _, e := range after.Edges {
		currentEdges[edgeKey(e)] = e
	}
	for k, e := range oldEdges {
		if _, ok := currentEdges[k]; !ok {
			diff.Edges = append(diff.Edges, EdgeChange{Change: Removed, From: e.From, Type: e.Type, To: e.To})
		}
	}
	for k, e := range currentEdges {
		previous, ok := oldEdges[k]
		switch {
		case !ok:
			diff.Edges = append(diff.Edges, EdgeChange{Change: Added, From: e.From, Type: e.Type, To: e.To})
		default:
			if fields := changedFields(previous.Properties, e.Properties); len(fields) > 0 {
				diff.Edges = append(diff.Edges, EdgeChange{Change: Changed, From: e.From, Type: e.Type, To: e.To, Fields: fields})
			}
		}
	}
	slices.SortFunc(diff.Edges, func(a, b EdgeChange) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Type, b.Type), cmp.Compare(a.To, b.To))
	})
	return diff
}

// changedFields compares two values by their JSON fields and returns the
// names of the fields that differ, sorted.
func changedFields(before, after any) []string {
	a, b := jsonFields(before), jsonFields(after)
	var fields []string
	for name := range a {
		if !reflect.DeepEqual(a[name], b[name]) {
			fields = append(fields, name)
		}
	}
	for name := range b {
		if _, ok := a[name]; !ok {
			fields = append(fields, name)
		}
	}
	slices.Sort(fields)
	return fields
}

func jsonFields(value any) map[string]any {
	data, _ := json.Marshal(value)
	fields := map[string]any{}
	_ = json.Unmarshal(data, &fields)
	return fields
}

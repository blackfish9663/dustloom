// Package store persists a validated workspace in SQLite and answers read
// queries about it.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"

	_ "modernc.org/sqlite"

	"github.com/blackfish9663/dustloom/internal/loom"
)

// SchemaVersion is kept in PRAGMA user_version. Create rebuilds a database with
// another version; OpenReadOnly rejects it. Bump it whenever the schema changes.
const SchemaVersion = 5 // 3: READS edges point from the app; 4: links store env; 5: databases and brokers

const schema = `
CREATE TABLE nodes (
  kind TEXT NOT NULL,
  id TEXT NOT NULL,
  properties TEXT NOT NULL,
  source_file TEXT NOT NULL,
  source_line INTEGER NOT NULL,
  PRIMARY KEY (kind, id)
);
CREATE TABLE edges (
  source_kind TEXT NOT NULL,
  source_id TEXT NOT NULL,
  type TEXT NOT NULL,
  target_kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  properties TEXT NOT NULL,
  source_file TEXT NOT NULL,
  source_line INTEGER NOT NULL,
  PRIMARY KEY (source_kind, source_id, type, target_kind, target_id)
);
CREATE TABLE files (
  path TEXT PRIMARY KEY,
  size INTEGER NOT NULL,
  mod_time INTEGER NOT NULL
);
CREATE INDEX idx_nodes_id ON nodes(id);
CREATE INDEX idx_edges_target ON edges(target_kind, target_id);
`

// Store is an open graph database.
type Store struct {
	db *sql.DB
}

// Path returns the database location for a workspace root.
func Path(root string) string {
	return filepath.Join(root, ".dustloom", "graph.db")
}

// Create opens the database at path for writing, creating it if needed.
func Create(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// OpenReadOnly opens an existing database without the ability to change it.
func OpenReadOnly(path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no index at %s: run 'dustloom index' first", path)
		}
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	if version != SchemaVersion {
		db.Close()
		return nil, fmt.Errorf("index at %s was built by a different Dustloom version: run 'dustloom index' again", path)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// migrate rebuilds the tables when the database has another schema version.
// The database only caches what the .loom files declare, so nothing is lost.
func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == SchemaVersion {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		"DROP TABLE IF EXISTS edges",
		"DROP TABLE IF EXISTS nodes",
		"DROP TABLE IF EXISTS files",
		schema,
		fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion),
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Replace swaps the whole stored graph for the workspace in one transaction.
// Callers must only pass a workspace without validation errors.
func (s *Store) Replace(workspace *loom.Workspace) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, table := range []string{"edges", "nodes", "files"} {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return err
		}
	}

	ids := make([]string, 0, len(workspace.Entities))
	for id := range workspace.Entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		entity := workspace.Entities[id]
		properties, err := json.Marshal(entity)
		if err != nil {
			return err
		}
		source := workspace.Sources[id]
		if _, err := tx.Exec(`INSERT INTO nodes(kind, id, properties, source_file, source_line) VALUES(?, ?, ?, ?, ?)`,
			entity.Kind, entity.ID, string(properties), source.Path, source.Line); err != nil {
			return err
		}
	}

	for _, edge := range workspace.Edges {
		from, to := workspace.Entities[edge.From], workspace.Entities[edge.To]
		properties, err := json.Marshal(edge.Properties)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO edges(source_kind, source_id, type, target_kind, target_id, properties, source_file, source_line) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			from.Kind, from.ID, edge.Type, to.Kind, to.ID, string(properties), edge.Declared.Path, edge.Declared.Line); err != nil {
			return fmt.Errorf("store edge %s %s %s: %w", edge.From, edge.Type, edge.To, err)
		}
	}

	for _, file := range workspace.Files {
		if _, err := tx.Exec(`INSERT INTO files(path, size, mod_time) VALUES(?, ?, ?)`,
			file.Path, file.Size, file.ModTime.UnixNano()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Stale returns the indexed files that changed or disappeared since the index
// was written. It does not detect new files.
func (s *Store) Stale() ([]string, error) {
	rows, err := s.db.Query(`SELECT path, size, mod_time FROM files ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changed []string
	for rows.Next() {
		var path string
		var size, modTime int64
		if err := rows.Scan(&path, &size, &modTime); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		switch {
		case err != nil:
			changed = append(changed, path+" (missing)")
		case info.Size() != size || info.ModTime().UnixNano() != modTime:
			changed = append(changed, path)
		}
	}
	return changed, rows.Err()
}

// Node is a stored entity and where it is declared. Source is empty for a
// dangling placeholder.
type Node struct {
	Entity loom.Entity
	Source loom.Source
}

// Key is the node identity, such as app:orders.
func (n Node) Key() string { return n.Entity.Kind + ":" + n.Entity.ID }

// Step is one edge reached by Trace. From and To keep the edge's real
// direction (initiator to target) whichever way it was followed.
type Step struct {
	Depth    int // 1 for edges of the start entity
	From     loom.Entity
	Type     string
	To       loom.Entity
	Link     loom.LinkProperties
	Declared loom.Source
}

const nodeColumns = `properties, source_file, source_line`

func scanNode(scan func(...any) error) (Node, error) {
	var properties, file string
	var line int
	if err := scan(&properties, &file, &line); err != nil {
		return Node{}, err
	}
	var node Node
	if err := json.Unmarshal([]byte(properties), &node.Entity); err != nil {
		return Node{}, err
	}
	node.Source = loom.Source{Path: file, Line: line}
	return node, nil
}

// List returns all entities, sorted by kind and id. A non-empty env keeps only
// entities that exist in that environment.
func (s *Store) List(env string) ([]Node, error) {
	rows, err := s.db.Query(`SELECT ` + nodeColumns + ` FROM nodes ORDER BY kind, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Node
	for rows.Next() {
		node, err := scanNode(rows.Scan)
		if err != nil {
			return nil, err
		}
		if env == "" || node.Entity.InEnvironment(env) {
			result = append(result, node)
		}
	}
	return result, rows.Err()
}

// Get returns one entity by kind and id.
func (s *Store) Get(kind, id string) (Node, error) {
	node, err := scanNode(s.db.QueryRow(`SELECT `+nodeColumns+` FROM nodes WHERE kind = ? AND id = ?`, kind, id).Scan)
	if err == sql.ErrNoRows {
		return Node{}, fmt.Errorf("entity %s:%s not found", kind, id)
	}
	return node, err
}

// Find returns the entity with an id, whatever its kind. IDs are unique.
func (s *Store) Find(id string) (Node, error) {
	node, err := scanNode(s.db.QueryRow(`SELECT `+nodeColumns+` FROM nodes WHERE id = ?`, id).Scan)
	if err == sql.ErrNoRows {
		return Node{}, fmt.Errorf("entity %q not found", id)
	}
	return node, err
}

// Trace walks edges depth-first from the entity with the given id, up to depth
// hops. Downstream (up false) follows outgoing edges: what the entity depends
// on. Upstream (up true) follows incoming edges: who depends on the entity. A
// non-empty env follows only edges that exist in that environment. Each edge
// is reported once per visit of its near end; entities are expanded once.
func (s *Store) Trace(id string, depth int, env string, up bool) (Node, []Step, error) {
	if depth < 1 {
		return Node{}, nil, fmt.Errorf("depth must be at least 1")
	}
	start, err := s.Find(id)
	if err != nil {
		return Node{}, nil, err
	}
	if env != "" && !start.Entity.InEnvironment(env) {
		return Node{}, nil, fmt.Errorf("%s is not deployed in %s", start.Key(), env)
	}

	flows, err := s.flows(start.Entity, up)
	if err != nil {
		return Node{}, nil, err
	}
	visited := map[string]bool{start.Key(): true}
	var steps []Step
	var walk func(current loom.Entity, level int) error
	walk = func(current loom.Entity, level int) error {
		if level > depth {
			return nil
		}
		edges, err := s.edges(current, up)
		if err != nil {
			return err
		}
		if level == 1 {
			// Data flows are followed from the start only, as in graph.Reach.
			edges = append(edges, flows...)
		}
		for _, step := range edges {
			if env != "" && !loom.EdgeApplies(step.From, step.To, step.Link.Env, env) {
				continue
			}
			step.Depth = level
			steps = append(steps, step)
			next := step.To
			if up {
				next = step.From
			}
			key := next.Kind + ":" + next.ID
			if !visited[key] {
				visited[key] = true
				if err := walk(next, level+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(start.Entity, 1); err != nil {
		return Node{}, nil, err
	}
	return start, steps, nil
}

// edges reads the edges leaving (or, with up, entering) one entity, all
// before the caller recurses, so no two queries are open at once.
func (s *Store) edges(entity loom.Entity, up bool) ([]Step, error) {
	near, far, order := "source", "target", "e.type, e.target_id"
	if up {
		near, far, order = "target", "source", "e.type, e.source_id"
	}
	rows, err := s.db.Query(`
SELECT e.type, e.properties, e.source_file, e.source_line, n.properties
FROM edges e
JOIN nodes n ON n.kind = e.`+far+`_kind AND n.id = e.`+far+`_id
WHERE e.`+near+`_kind = ? AND e.`+near+`_id = ?
ORDER BY `+order, entity.Kind, entity.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Step
	for rows.Next() {
		var step Step
		var linkProperties, otherProperties string
		if err := rows.Scan(&step.Type, &linkProperties, &step.Declared.Path, &step.Declared.Line, &otherProperties); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(linkProperties), &step.Link); err != nil {
			return nil, err
		}
		var other loom.Entity
		if err := json.Unmarshal([]byte(otherProperties), &other); err != nil {
			return nil, err
		}
		if up {
			step.From, step.To = other, entity
		} else {
			step.From, step.To = entity, other
		}
		result = append(result, step)
	}
	return result, rows.Err()
}

// flows returns the data flows of one entity as steps: down, from it to the
// writers of what it reads or consumes; up, from the readers of what it writes
// or publishes to it. See loom.Flows.
func (s *Store) flows(entity loom.Entity, up bool) ([]Step, error) {
	workspace, err := s.Workspace()
	if err != nil {
		return nil, err
	}
	var result []Step
	for _, flow := range loom.Flows(workspace) { // sorted by reader, then writer
		if !up && flow.From == entity.ID || up && flow.To == entity.ID {
			result = append(result, Step{From: workspace.Entities[flow.From], Type: flow.Type, To: workspace.Entities[flow.To],
				Link: flow.Properties, Declared: flow.Declared})
		}
	}
	return result, nil
}

// Workspace loads the whole stored graph, for comparison with the files.
func (s *Store) Workspace() (*loom.Workspace, error) {
	nodes, err := s.List("")
	if err != nil {
		return nil, err
	}
	workspace := &loom.Workspace{Entities: map[string]loom.Entity{}, Sources: map[string]loom.Source{}}
	for _, node := range nodes {
		workspace.Entities[node.Entity.ID] = node.Entity
		if !node.Entity.Dangling {
			workspace.Sources[node.Entity.ID] = node.Source
		}
	}
	rows, err := s.db.Query(`SELECT source_id, type, target_id, properties, source_file, source_line FROM edges ORDER BY source_id, type, target_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var edge loom.Edge
		var properties string
		if err := rows.Scan(&edge.From, &edge.Type, &edge.To, &properties, &edge.Declared.Path, &edge.Declared.Line); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(properties), &edge.Properties); err != nil {
			return nil, err
		}
		workspace.Edges = append(workspace.Edges, edge)
	}
	return workspace, rows.Err()
}

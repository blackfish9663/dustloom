package loom

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxIDLength = 128
	idRule      = "use lowercase letters, digits, '.', '-', and '_', starting with a letter or digit (at most 128 characters)"
)

var (
	idPattern           = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	endpointPattern     = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|\*) /`)
	yamlLinePattern     = regexp.MustCompile(`^line (\d+): (.*)$`)
	unknownFieldPattern = regexp.MustCompile(`^field (\S+) not found in type loom\.(\w+)$`)
	structNames         = map[string]string{
		"File": "file", "Entity": "entity", "Deploy": "deploy entry", "Link": "link",
		"Publish": "publish entry", "Consumer": "consume entry",
	}
	// skippedDirs hold dependencies and build output. Hidden directories, such
	// as .git and .venv, are skipped as well.
	skippedDirs = map[string]bool{
		"node_modules": true, "vendor": true, "venv": true, "__pycache__": true,
		"dist": true, "build": true, "target": true,
	}
)

// kinds lists the entity kinds, in the order messages name them.
var kinds = []string{"app", "web-app", "redis", "postgres", "mysql", "mongodb", "kafka", "rabbitmq"}

// linkType describes one link type.
type linkType struct {
	target string   // the kind of entity it must point to
	fields []string // the fields it allows besides type, to, via, env, and note
}

// linkTypeNames lists the link types, in the order messages name them.
var linkTypeNames = []string{"http", "redis", "postgres", "mysql", "mongodb", "kafka", "rabbitmq"}

var linkTypes = map[string]linkType{
	"http":     {target: "app", fields: []string{"endpoints"}},
	"redis":    {target: "redis", fields: []string{"access", "db", "keys"}},
	"postgres": {target: "postgres", fields: []string{"access", "database", "tables"}},
	"mysql":    {target: "mysql", fields: []string{"access", "database", "tables"}},
	"mongodb":  {target: "mongodb", fields: []string{"access", "database", "collections"}},
	"kafka":    {target: "kafka", fields: []string{"produce", "consume", "group"}},
	"rabbitmq": {target: "rabbitmq", fields: []string{"vhost", "publish", "consume"}},
}

// commonLinkFields are allowed on every link type.
var commonLinkFields = []string{"via", "env", "note"}

// canLink reports whether entities of a kind may declare links. Only apps and
// web apps start connections; infrastructure is linked to.
func canLink(kind string) bool { return kind == "app" || kind == "web-app" }

// ResolveRoot returns the absolute, symlink-free path of an existing directory.
func ResolveRoot(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("root %s does not exist", absolute)
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("root %s is not a directory", absolute)
	}
	return resolved, nil
}

// IndexRoot discovers, parses, and validates every .loom and infra.loom file
// under root. The workspace is complete only when the returned problems
// contain no errors (see CountErrors).
func IndexRoot(root string) (*Workspace, []Problem) {
	workspace := &Workspace{Entities: map[string]Entity{}, Sources: map[string]Source{}}
	resolved, err := ResolveRoot(root)
	if err != nil {
		return workspace, []Problem{{Code: CodeInvalidRoot, Message: err.Error()}}
	}
	workspace.Root = resolved

	paths, problems := discover(resolved)
	var declared []*declaration
	for _, path := range paths {
		file, declarations, fileProblems := parseFile(path)
		problems = append(problems, fileProblems...)
		if file.Path != "" {
			workspace.Files = append(workspace.Files, file)
		}
		for _, d := range declarations {
			if previous, exists := workspace.Sources[d.entity.ID]; exists {
				problems = append(problems, Problem{Path: d.path, Line: d.line, Code: CodeDuplicateID,
					Message: fmt.Sprintf("duplicate id %q: also declared at %s", d.entity.ID, previous)})
				continue
			}
			workspace.Entities[d.entity.ID] = d.entity
			workspace.Sources[d.entity.ID] = Source{Path: d.path, Line: d.line}
			declared = append(declared, d)
		}
	}
	placeholders := map[string]Entity{}
	for _, d := range declared {
		problems = append(problems, workspace.addEdges(d, placeholders)...)
	}
	maps.Copy(workspace.Entities, placeholders)
	return workspace, problems
}

// IgnoreFile is the name of the file that lists paths for discovery to skip.
const IgnoreFile = ".loomignore"

// discover returns the sorted paths of all .loom and infra.loom files under
// root. It skips hidden, dependency, and build directories, and anything a
// .loomignore file matches. Directories that cannot be read are skipped with a
// warning.
func discover(root string) ([]string, []Problem) {
	var paths []string
	var problems []Problem
	ignores := map[string][]ignorePattern{} // by the directory holding the .loomignore
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
				err = pathErr.Err
			}
			problems = append(problems, Problem{Path: path, Code: CodeDirUnreadable, Message: "skipped: " + err.Error(), Warning: true})
			return nil
		}
		if path != root {
			name := entry.Name()
			if entry.IsDir() && (skippedDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			if ignored(root, path, entry.IsDir(), ignores) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if entry.IsDir() {
			ignoreFile := filepath.Join(path, IgnoreFile)
			if problem, outside := linksOutside(root, ignoreFile); outside {
				problems = append(problems, problem)
				return nil
			}
			patterns, ignoreProblems := readIgnoreFile(ignoreFile)
			problems = append(problems, ignoreProblems...)
			if len(patterns) > 0 {
				ignores[path] = patterns
			}
			return nil
		}
		if entry.Name() == ".loom" || entry.Name() == "infra.loom" {
			if problem, outside := linksOutside(root, path); outside {
				problems = append(problems, problem)
				return nil
			}
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	if len(paths) == 0 {
		problems = append(problems, Problem{Path: root, Code: CodeNoFiles, Message: "no .loom or infra.loom files found"})
	}
	return paths, problems
}

// linksOutside reports a file that is a symbolic link to somewhere outside
// root, so that indexing a workspace never reads files beyond it. Links that
// stay inside root, and paths that do not exist, are fine.
func linksOutside(root, path string) (Problem, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return Problem{}, false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Problem{Path: path, Code: CodeReadFailed, Warning: true,
			Message: "skipped: broken symbolic link"}, true
	}
	if rel, err := filepath.Rel(root, target); err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return Problem{}, false
	}
	return Problem{Path: path, Code: CodeReadFailed, Warning: true,
		Message: "skipped: symbolic link to a file outside the root"}, true
}

// MaxFileSize is the largest .loom file Dustloom reads. Real files are a few
// kilobytes; the limit keeps a stray or hostile file from exhausting memory.
const MaxFileSize = 1 << 20

// ignorePattern is one line of a .loomignore file. A pattern without "/" matches
// a file or directory name at any depth; a pattern with "/" matches a path
// relative to the .loomignore's directory. A trailing "/" matches directories
// only. Patterns use filepath.Match syntax.
type ignorePattern struct {
	pattern  string
	anchored bool
	dirOnly  bool
}

// readIgnoreFile parses a .loomignore file. A missing file has no patterns.
// Lines that cannot be used are skipped with a warning.
func readIgnoreFile(path string) ([]ignorePattern, []Problem) {
	if _, err := os.Stat(path); err != nil {
		// Missing, or inside a directory that cannot be read, which discover
		// already reports.
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Problem{{Path: path, Code: CodeReadFailed, Message: "skipped: " + err.Error(), Warning: true}}
	}
	var patterns []ignorePattern
	var problems []Problem
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		warn := func(message string) {
			problems = append(problems, Problem{Path: path, Line: i + 1, Code: CodeIgnorePattern, Message: message, Warning: true})
		}
		if strings.HasPrefix(line, "!") {
			warn("negation (!) is not supported; line ignored")
			continue
		}
		p := ignorePattern{}
		p.dirOnly = strings.HasSuffix(line, "/")
		line = strings.Trim(line, "/")
		p.anchored = strings.Contains(line, "/")
		p.pattern = filepath.FromSlash(line)
		if _, err := filepath.Match(p.pattern, ""); err != nil || line == "" {
			warn(fmt.Sprintf("invalid pattern %q; line ignored", strings.TrimSpace(raw)))
			continue
		}
		patterns = append(patterns, p)
	}
	return patterns, problems
}

// ignored reports whether a .loomignore in one of path's parent directories,
// up to root, matches path.
func ignored(root, path string, isDir bool, ignores map[string][]ignorePattern) bool {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		for _, p := range ignores[dir] {
			if p.dirOnly && !isDir {
				continue
			}
			subject := filepath.Base(path)
			if p.anchored {
				subject, _ = filepath.Rel(dir, path)
			}
			if match, _ := filepath.Match(p.pattern, subject); match {
				return true
			}
		}
		if dir == root || dir == filepath.Dir(dir) {
			return false
		}
	}
}

// declaration is one entity as found in a file, with the positions needed for
// diagnostics.
type declaration struct {
	path       string
	line       int
	entity     Entity
	linkLines  []int
	validLinks []bool
}

func (d *declaration) problem(line int, code Code, format string, args ...any) Problem {
	problem := Problem{Path: d.path, Line: line, Code: code, EntityID: d.entity.ID, Message: fmt.Sprintf(format, args...)}
	if isKind(d.entity.Kind) {
		problem.EntityKind = d.entity.Kind
	}
	return problem
}

func (d *declaration) linkLine(index int) int {
	if index < len(d.linkLines) && d.linkLines[index] > 0 {
		return d.linkLines[index]
	}
	return d.line
}

func parseFile(path string) (SourceFile, []*declaration, []Problem) {
	info, err := os.Stat(path)
	if err != nil {
		return SourceFile{}, nil, []Problem{{Path: path, Code: CodeReadFailed, Message: err.Error()}}
	}
	source := SourceFile{Path: path, Size: info.Size(), ModTime: info.ModTime()}
	if info.Size() > MaxFileSize {
		return source, nil, []Problem{{Path: path, Code: CodeReadFailed,
			Message: fmt.Sprintf("file is %d bytes; .loom files are limited to %d (1 MiB)", info.Size(), MaxFileSize)}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return source, nil, []Problem{{Path: path, Code: CodeReadFailed, Message: err.Error()}}
	}

	var file File
	var problems []Problem
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil {
		var typeErr *yaml.TypeError
		switch {
		case errors.Is(err, io.EOF):
			return source, nil, []Problem{{Path: path, Code: CodeEmptyFile, Message: "file is empty: add loom: 1 and at least one entity"}}
		case errors.As(err, &typeErr):
			// Decoding continues past type errors, so report them and keep validating.
			for _, message := range typeErr.Errors {
				problems = append(problems, yamlProblem(path, message))
			}
		default:
			problem := yamlProblem(path, strings.TrimPrefix(err.Error(), "yaml: "))
			problem.Code = CodeYAMLSyntax
			problem.Message = "invalid YAML: " + problem.Message
			return source, nil, []Problem{problem}
		}
	}
	if file.Loom != 1 {
		problems = append(problems, Problem{Path: path, Code: CodeWrongVersion, Message: "loom must equal 1"})
	}
	if len(file.Entities) == 0 {
		problems = append(problems, Problem{Path: path, Code: CodeNoEntities, Message: "entities must not be empty"})
	}

	var document yaml.Node
	_ = yaml.Unmarshal(data, &document)
	if len(document.Content) > 0 {
		problems = append(problems, textProblems(path, document.Content[0], reflect.TypeFor[File](), "")...)
	}
	entityLines, linkLines := positionsOf(&document)

	var declarations []*declaration
	for i, entity := range file.Entities {
		d := &declaration{path: path, line: lineAt(entityLines, i), entity: entity}
		if i < len(linkLines) {
			d.linkLines = linkLines[i]
		}
		entityProblems, usable := validateEntity(d)
		problems = append(problems, entityProblems...)
		if usable {
			declarations = append(declarations, d)
		}
	}
	return source, declarations, problems
}

// yamlProblem turns a yaml.v3 message such as "line 4: field x not found in
// type loom.Entity" into a Problem with a line number and a friendlier message.
func yamlProblem(path, message string) Problem {
	problem := Problem{Path: path, Code: CodeWrongType, Message: message}
	if match := yamlLinePattern.FindStringSubmatch(message); match != nil {
		problem.Line, _ = strconv.Atoi(match[1])
		problem.Message = match[2]
	}
	if match := unknownFieldPattern.FindStringSubmatch(problem.Message); match != nil {
		problem.Code = CodeUnknownField
		problem.Message = fmt.Sprintf("unknown field %q in %s", match[1], structNames[match[2]])
	}
	return problem
}

// textProblems reports values that YAML reads as a number, boolean, or null
// where the schema expects text, such as name: 5. Decoding into a Go string
// would accept them silently, so the parsed node tree is walked alongside the
// Go type of each field.
func textProblems(path string, node *yaml.Node, t reflect.Type, field string) []Problem {
	var problems []Problem
	switch t.Kind() {
	case reflect.String:
		if node.Kind == yaml.ScalarNode && node.Tag != "!!str" {
			problems = append(problems, Problem{Path: path, Line: node.Line, Code: CodeWrongType, Message: notTextMessage(field, node)})
		}
	case reflect.Slice:
		if node.Kind == yaml.SequenceNode {
			for _, item := range node.Content {
				problems = append(problems, textProblems(path, item, t.Elem(), field)...)
			}
		}
	case reflect.Struct:
		if node.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(node.Content); i += 2 {
				name := node.Content[i].Value
				if fieldType, ok := yamlFieldType(t, name); ok {
					problems = append(problems, textProblems(path, node.Content[i+1], fieldType, name)...)
				}
			}
		}
	}
	return problems
}

func notTextMessage(field string, node *yaml.Node) string {
	switch node.Tag {
	case "!!null":
		return fmt.Sprintf("%s must be text, not empty: give it a value, or remove it", field)
	case "!!bool":
		return fmt.Sprintf("%s must be text, not the boolean %s: quote it as \"%s\"", field, node.Value, node.Value)
	case "!!int", "!!float":
		return fmt.Sprintf("%s must be text, not the number %s: quote it as \"%s\"", field, node.Value, node.Value)
	default:
		return fmt.Sprintf("%s must be text, not %s", field, node.Tag)
	}
}

// yamlFieldType returns the type of the struct field with the given yaml key.
func yamlFieldType(t reflect.Type, key string) (reflect.Type, bool) {
	for _, field := range reflect.VisibleFields(t) {
		if !field.Anonymous && yamlKey(field) == key { // fields of inline structs are visible too
			return field.Type, true
		}
	}
	return nil, false
}

// positionsOf returns the line of each entity and of each entity's links.
func positionsOf(document *yaml.Node) (entityLines []int, linkLines [][]int) {
	if document.Kind != yaml.DocumentNode || len(document.Content) == 0 {
		return nil, nil
	}
	entities := mappingValue(document.Content[0], "entities")
	if entities == nil || entities.Kind != yaml.SequenceNode {
		return nil, nil
	}
	for _, item := range entities.Content {
		entityLines = append(entityLines, item.Line)
		var lines []int
		if links := mappingValue(item, "links"); links != nil && links.Kind == yaml.SequenceNode {
			for _, link := range links.Content {
				lines = append(lines, link.Line)
			}
		}
		linkLines = append(linkLines, lines)
	}
	return entityLines, linkLines
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func lineAt(lines []int, index int) int {
	if index < len(lines) {
		return lines[index]
	}
	return 0
}

// validateEntity checks one entity against the rules of the JSON Schema. It
// reports whether the entity can join the graph (it has a usable kind and id).
func validateEntity(d *declaration) (problems []Problem, usable bool) {
	e := d.entity
	if e.ID == "" {
		return []Problem{{Path: d.path, Line: d.line, Code: CodeMissingID, Message: "entity is missing id"}}, false
	}
	switch {
	case e.Kind == "":
		return []Problem{d.problem(d.line, CodeMissingKind, "missing kind: use %s", joinOr(kinds))}, false
	case !isKind(e.Kind):
		return []Problem{d.problem(d.line, CodeUnknownKind, "unsupported kind %q: use %s", e.Kind, joinOr(kinds))}, false
	}

	add := func(line int, code Code, format string, args ...any) {
		problems = append(problems, d.problem(line, code, format, args...))
	}
	if !validID(e.ID) {
		add(d.line, CodeInvalidID, "invalid id %q: %s", e.ID, idRule)
	}
	if e.System != "" && !validID(e.System) {
		add(d.line, CodeInvalidID, "invalid system %q: %s", e.System, idRule)
	}
	if e.Deploy != nil && len(e.Deploy) == 0 {
		add(d.line, CodeInvalidDeploy, "deploy must have at least one entry")
	}
	for _, deploy := range e.Deploy {
		switch {
		case deploy.Cluster == "":
			add(d.line, CodeInvalidDeploy, "deploy entry is missing cluster")
		case !validID(deploy.Cluster):
			add(d.line, CodeInvalidID, "invalid cluster %q: %s", deploy.Cluster, idRule)
		}
	}
	seenTags := map[string]bool{}
	for _, tag := range e.Tags {
		if seenTags[tag] {
			add(d.line, CodeDuplicateTag, "duplicate tag %q", tag)
		}
		seenTags[tag] = true
	}
	for _, field := range fieldsOfOtherKinds(e) {
		add(d.line, CodeFieldNotAllowed, "field %q is not allowed on %s", field, e.Kind)
	}
	if e.Kind == "redis" && e.Mode != "" && !oneOf(e.Mode, "standalone", "sentinel", "cluster") {
		add(d.line, CodeInvalidMode, "invalid mode %q: use standalone, sentinel, or cluster", e.Mode)
	}

	d.validLinks = make([]bool, len(e.Links))
	if !canLink(e.Kind) {
		return problems, true // links here are already reported above
	}
	seenLinks := map[string]bool{}
	for i, link := range e.Links {
		line := d.linkLine(i)
		report := func(code Code, format string, args ...any) { add(line, code, format, args...) }
		valid := validateLink(e, link, report)
		key := link.Type + "\x00" + link.To
		if valid && seenLinks[key] {
			report(CodeDuplicateLink, "duplicate %s link to %q: merge them into one link", link.Type, link.To)
			valid = false
		}
		seenLinks[key] = true
		d.validLinks[i] = valid
	}
	return problems, true
}

// validateLink reports problems with one link and whether it can become an edge.
func validateLink(e Entity, link Link, report func(code Code, format string, args ...any)) bool {
	spec, known := linkTypes[link.Type]
	switch {
	case link.Type == "":
		report(CodeMissingLinkType, "link is missing type: use %s", joinOr(linkTypeNames))
		return false
	case !known:
		report(CodeUnknownLinkType, "unsupported link type %q: use %s", link.Type, joinOr(linkTypeNames))
		return false
	}
	valid := true
	if link.Type != "http" && e.Kind != "app" {
		report(CodeLinkNotAllowed, "%s links are only allowed on app, not %s", link.Type, e.Kind)
		valid = false
	}
	for _, field := range setLinkFields(link.LinkProperties) {
		if !oneOf(field, spec.fields...) && !oneOf(field, commonLinkFields...) {
			report(CodeFieldNotAllowed, "field %q is not allowed on %s links", field, link.Type)
		}
	}

	for _, endpoint := range link.Endpoints {
		if !endpointPattern.MatchString(endpoint) {
			report(CodeInvalidEndpoint, `invalid endpoint %q: use "METHOD /path", for example "GET /v1/orders"`, endpoint)
		}
	}
	if oneOf("access", spec.fields...) {
		switch link.Access {
		case "read", "write", "readwrite":
		case "":
			report(CodeInvalidAccess, "%s link to %q is missing access: use read, write, or readwrite", link.Type, link.To)
			valid = false
		default:
			report(CodeInvalidAccess, "invalid access %q: use read, write, or readwrite", link.Access)
			valid = false
		}
	}
	if link.DB != nil && *link.DB < 0 {
		report(CodeInvalidDB, "db must be 0 or greater, not %d", *link.DB)
	}
	checkNames(report, "tables", link.Tables)
	checkNames(report, "collections", link.Collections)
	checkNames(report, "produce", link.Produce)
	switch link.Type {
	case "kafka":
		if len(link.Produce) == 0 && len(link.Consume) == 0 {
			report(CodeMissingDirection, "kafka link to %q must list the topics it produces, consumes, or both", link.To)
			valid = false
		}
		var topics []string
		for _, entry := range link.Consume {
			if entry.queueEntry() {
				report(CodeInvalidConsume, "consume entries on kafka links are topic names, not queue entries")
				continue
			}
			topics = append(topics, entry.Topic)
		}
		checkNames(report, "consume", topics)
		if link.Group != "" && len(link.Consume) == 0 {
			report(CodeFieldNotAllowed, `field "group" needs consume: it names the consumer group of the consuming app`)
		}
	case "rabbitmq":
		if len(link.Publish) == 0 && len(link.Consume) == 0 {
			report(CodeMissingDirection, "rabbitmq link to %q must list what it publishes, consumes, or both", link.To)
			valid = false
		}
		for _, entry := range link.Publish {
			switch {
			case entry.Exchange == "" && entry.Queue == "":
				report(CodeInvalidPublish, "publish entry needs exchange, or queue for the default exchange")
			case entry.Exchange != "" && entry.Queue != "":
				report(CodeInvalidPublish, "publish entry has both exchange and queue: use one")
			case entry.Queue != "" && entry.RoutingKeys != nil:
				report(CodeInvalidPublish, "routing_keys needs exchange: the default exchange routes to queue %q by its name", entry.Queue)
			}
		}
		for _, entry := range link.Consume {
			switch {
			case !entry.queueEntry():
				report(CodeInvalidConsume, "consume entries on rabbitmq links are queue entries such as {queue: billing}, not names")
			case entry.Queue == "":
				report(CodeInvalidConsume, "consume entry is missing queue")
			case entry.RoutingKeys != nil && entry.Exchange == "":
				report(CodeInvalidConsume, "routing_keys needs exchange: they bind queue %q to that exchange", entry.Queue)
			}
		}
	}

	switch {
	case link.To == "":
		report(CodeMissingTarget, "%s link is missing to", link.Type)
		valid = false
	case !validID(link.To):
		report(CodeInvalidID, "invalid link target %q: %s", link.To, idRule)
		valid = false
	}

	if link.Env != nil && len(link.Env) == 0 {
		report(CodeInvalidEnv, "env must list at least one environment, or be left out")
	}
	envs, all := e.Environments()
	seenEnvs := map[string]bool{}
	for _, env := range link.Env {
		switch {
		case env == "":
			report(CodeInvalidEnv, "env must not contain an empty name")
		case seenEnvs[env]:
			report(CodeInvalidEnv, "duplicate env %q", env)
		case !all && !oneOf(env, envs...):
			report(CodeInvalidEnv, "env %q is not one of its deploy environments (%s)", env, strings.Join(envs, ", "))
		}
		seenEnvs[env] = true
	}
	return valid
}

// checkNames reports empty and duplicate names in a list such as tables.
func checkNames(report func(code Code, format string, args ...any), field string, names []string) {
	seen := map[string]bool{}
	for _, name := range names {
		switch {
		case strings.TrimSpace(name) == "":
			report(CodeInvalidName, "%s must not contain an empty name", field)
		case seen[name]:
			report(CodeInvalidName, "duplicate name %q in %s", name, field)
		}
		seen[name] = true
	}
}

// setLinkFields returns the yaml keys of the link properties that are set.
func setLinkFields(properties LinkProperties) []string {
	var fields []string
	value := reflect.ValueOf(properties)
	for i := range value.NumField() {
		if !value.Field(i).IsZero() {
			fields = append(fields, yamlKey(value.Type().Field(i)))
		}
	}
	return fields
}

func yamlKey(field reflect.StructField) string {
	key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
	return key
}

// environmentProblems checks that the target of a link exists in every
// environment where the link applies.
func environmentProblems(d *declaration, line int, link Link, target Entity) []Problem {
	targetEnvs, targetAll := target.Environments()
	if targetAll {
		return nil
	}
	envs := link.Env
	if len(envs) == 0 {
		var all bool
		envs, all = d.entity.Environments()
		if all {
			return nil
		}
	}
	var problems []Problem
	for _, env := range envs {
		if !oneOf(env, targetEnvs...) {
			problems = append(problems, d.problem(line, CodeEnvTargetMissing,
				"links to %q in %s, but %s is not deployed in %s: limit the link with env, or deploy %s there",
				link.To, env, link.To, env, link.To))
		}
	}
	return problems
}

// addEdges turns the valid links of a declaration into edges, checking that
// each target exists and has the right kind. A target that no file declares
// becomes a dangling placeholder, with a warning, so the rest of the graph can
// still be indexed.
func (w *Workspace) addEdges(d *declaration, placeholders map[string]Entity) []Problem {
	var problems []Problem
	for i, link := range d.entity.Links {
		if i >= len(d.validLinks) || !d.validLinks[i] {
			continue
		}
		line := d.linkLine(i)
		target, exists := w.Entities[link.To]
		kind := linkTypes[link.Type].target
		if !exists {
			if placeholder, seen := placeholders[link.To]; seen && placeholder.Kind != kind {
				problems = append(problems, d.problem(line, CodeDanglingConflict,
					"links to dangling id %q as %s, but another link uses it as %s: declare it, or fix the link",
					link.To, article(kind), article(placeholder.Kind)))
				continue
			}
			target = Entity{Kind: kind, ID: link.To, Dangling: true}
			placeholders[link.To] = target
			warning := d.problem(line, CodeDanglingLink, "links to dangling id %q: it is not declared under %s", link.To, w.Root)
			warning.Warning = true
			problems = append(problems, warning)
		}
		if target.Kind != kind {
			name := link.Type
			if name == "http" {
				name = "HTTP"
			}
			problems = append(problems, d.problem(line, CodeWrongTargetKind, "%s link must target %s, not %s %q", name, article(kind), target.Kind, link.To))
			continue
		}
		problems = append(problems, environmentProblems(d, line, link, target)...)
		w.Edges = append(w.Edges, edgesOf(d.entity.ID, link, Source{Path: d.path, Line: line})...)
	}
	return problems
}

// edgesOf returns the edges a valid link creates. Each edge carries the link
// properties that concern it: a PUBLISHES edge has no consume entries.
func edgesOf(from string, link Link, declared Source) []Edge {
	edge := func(edgeType string, properties LinkProperties) Edge {
		return Edge{From: from, Type: edgeType, To: link.To, Declared: declared, Properties: properties}
	}
	properties := link.LinkProperties
	var edges []Edge
	switch link.Type {
	case "http":
		edges = append(edges, edge("HTTP", properties))
	case "kafka", "rabbitmq":
		if len(link.Produce) > 0 || len(link.Publish) > 0 {
			publishes := properties
			publishes.Consume, publishes.Group = nil, ""
			edges = append(edges, edge("PUBLISHES", publishes))
		}
		if len(link.Consume) > 0 {
			consumes := properties
			consumes.Produce, consumes.Publish = nil, nil
			edges = append(edges, edge("CONSUMES", consumes))
		}
	default: // data stores
		if link.Access == "write" || link.Access == "readwrite" {
			edges = append(edges, edge("WRITES", properties))
		}
		if link.Access == "read" || link.Access == "readwrite" {
			edges = append(edges, edge("READS", properties))
		}
	}
	return edges
}

func fieldsOfOtherKinds(e Entity) []string {
	var fields []string
	if e.Kind != "app" && e.Language != "" {
		fields = append(fields, "language")
	}
	if e.Kind != "web-app" && e.URL != "" {
		fields = append(fields, "url")
	}
	if e.Kind != "web-app" && e.Framework != "" {
		fields = append(fields, "framework")
	}
	if e.Kind != "redis" && e.Mode != "" {
		fields = append(fields, "mode")
	}
	if !canLink(e.Kind) && e.Links != nil {
		fields = append(fields, "links")
	}
	return fields
}

// article returns the kind with "a" or "an", such as "an app".
func article(kind string) string {
	if strings.ContainsAny(kind[:1], "aeiou") {
		return "an " + kind
	}
	return "a " + kind
}

func isKind(kind string) bool { return oneOf(kind, kinds...) }

// joinOr joins words as "a, b, or c" ("a or b" for two).
func joinOr(words []string) string {
	if len(words) < 3 {
		return strings.Join(words, " or ")
	}
	return strings.Join(words[:len(words)-1], ", ") + ", or " + words[len(words)-1]
}

func validID(value string) bool { return len(value) <= maxIDLength && idPattern.MatchString(value) }

func oneOf(value string, options ...string) bool {
	return slices.Contains(options, value)
}

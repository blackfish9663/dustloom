package loom

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var yamlBlock = regexp.MustCompile("(?s)```yaml\n(.*?)```")

// TestDocExamplesAreValid validates every complete .loom example (a YAML block
// with "loom: 1") in the docs and the agent skill. Dangling links are allowed,
// because examples link to services they do not declare.
func TestDocExamplesAreValid(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "docs", "*.md"))
	skill, _ := filepath.Glob(filepath.Join("..", "..", "agents", "*", "*", "*.md"))
	files = append(append(files, skill...), filepath.Join("..", "..", "README.md"))
	checked := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range yamlBlock.FindAllStringSubmatch(string(data), -1) {
			if !regexp.MustCompile(`(?m)^loom: 1\b`).MatchString(match[1]) {
				continue
			}
			checked++
			root := writeFiles(t, map[string]string{"repo/.loom": match[1]})
			_, problems := IndexRoot(root)
			for _, problem := range problems {
				if problem.Code != CodeDanglingLink {
					t.Errorf("%s: example starting %q: %s", path, firstLine(match[1]), problem)
				}
			}
		}
	}
	if checked < 5 {
		t.Errorf("checked only %d examples; is the pattern still right?", checked)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// TestSkillMetadata checks the Agent Skills frontmatter: name matches the
// directory, and the description fits the 1024-character limit.
func TestSkillMetadata(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join("..", "..", "agents", "skills", "*"))
	if len(dirs) == 0 {
		t.Fatal("no skills found")
	}
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.SplitN(string(data), "---\n", 3)
		if len(parts) != 3 || parts[0] != "" {
			t.Fatalf("%s: SKILL.md must start with --- frontmatter ---", dir)
		}
		var meta struct{ Name, Description string }
		if err := yaml.Unmarshal([]byte(parts[1]), &meta); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if meta.Name != filepath.Base(dir) || !regexp.MustCompile(`^[a-z0-9-]{1,64}$`).MatchString(meta.Name) {
			t.Errorf("%s: name %q must be the directory name, lowercase letters, digits, and hyphens", dir, meta.Name)
		}
		if meta.Description == "" || len(meta.Description) > 1024 {
			t.Errorf("%s: description must be 1-1024 characters, is %d", dir, len(meta.Description))
		}
	}
}

func TestCIExamplesParse(t *testing.T) {
	paths, _ := filepath.Glob(filepath.Join("..", "..", "examples", "ci", "*.yml"))
	if len(paths) == 0 {
		t.Fatal("no CI examples")
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document map[string]any
		if err := yaml.Unmarshal(data, &document); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if !strings.Contains(string(data), "dustloom check") {
			t.Errorf("%s does not run dustloom check", path)
		}
	}
}

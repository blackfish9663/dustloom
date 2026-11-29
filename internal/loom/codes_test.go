package loom

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every code must be documented in the CLI reference.
func TestCodesAreDocumented(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "cli.md"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[Code]bool{}
	for _, code := range AllCodes {
		if seen[code] {
			t.Errorf("code %q is listed twice", code)
		}
		seen[code] = true
		if !strings.Contains(string(data), "`"+string(code)+"`") {
			t.Errorf("code %q is not documented in docs/cli.md", code)
		}
	}
}

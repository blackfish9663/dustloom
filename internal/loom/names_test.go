package loom

import (
	"regexp"
	"strings"
	"testing"
)

// TestGlobMatchesRegexpSemantics compares glob with the regular expression it
// replaced: * is any text, ? one character, everything else literal.
func TestGlobMatchesRegexpSemantics(t *testing.T) {
	patterns := []string{"*", "?", "order:*", "order:?", "*:loc:*", "a*b*c", "a?c", "**", "x.y*", "[a]*", "é?", "order:*:items", "*42", "*x", "a*", "?*?"}
	keys := []string{"", "a", "order:", "order:1", "order:12", "courier:loc:7", "abc", "aXbYc", "ac", "x.y", "xzy", "[a]b", "éé", "order:7:items", "id42", "a*b", "*yx", "*", "**x"}
	for _, p := range patterns {
		expression := strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(p))
		re := regexp.MustCompile("^" + expression + "$")
		for _, k := range keys {
			if got, want := glob(p, k), re.MatchString(k); got != want {
				t.Errorf("glob(%q, %q) = %v, want %v", p, k, got, want)
			}
		}
	}
	if glob("order:1", "order:1") {
		t.Error("a key without wildcards is not a pattern")
	}
}

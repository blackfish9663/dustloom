package loom

import "strings"

// NameMatches reports whether a declared resource name answers a query. Names
// compare without case. Redis key patterns and endpoint paths with {params}
// also match concrete keys and paths, and a table matches with or without
// its schema.
func NameMatches(kind, declared, query string) bool {
	if strings.EqualFold(declared, query) {
		return true
	}
	switch kind {
	case "endpoint":
		return endpointMatches(declared, query)
	case "key":
		return glob(declared, query) || glob(query, declared)
	case "table":
		_, declaredTable, declaredQualified := strings.Cut(declared, ".")
		_, queryTable, queryQualified := strings.Cut(query, ".")
		return declaredQualified && !queryQualified && strings.EqualFold(declaredTable, query) ||
			queryQualified && !declaredQualified && strings.EqualFold(declared, queryTable)
	}
	return false
}

// endpointMatches compares "METHOD /path" entries. A query without a method
// matches any method, as does the method "*". Path segments in braces, such
// as {id}, match any segment.
func endpointMatches(declared, query string) bool {
	declaredMethod, declaredPath, _ := strings.Cut(declared, " ")
	queryMethod, queryPath := "*", query
	if method, path, ok := strings.Cut(query, " "); ok {
		queryMethod, queryPath = method, path
	}
	if declaredMethod != "*" && queryMethod != "*" && !strings.EqualFold(declaredMethod, queryMethod) {
		return false
	}
	a, b := strings.Split(strings.Trim(declaredPath, "/"), "/"), strings.Split(strings.Trim(queryPath, "/"), "/")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && !param(a[i]) && !param(b[i]) {
			return false
		}
	}
	return true
}

func param(segment string) bool {
	return strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")
}

// glob matches a Redis key pattern, where * is any text and ? one character.
func glob(pattern, key string) bool {
	if !strings.ContainsAny(pattern, "*?") {
		return false
	}
	p, k := []rune(pattern), []rune(key)
	// Greedy match with backtracking to the last *, linear in practice.
	pi, ki, star, mark := 0, 0, -1, 0
	for ki < len(k) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ki
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == k[ki]):
			pi++
			ki++
		case star >= 0:
			pi = star + 1
			mark++
			ki = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

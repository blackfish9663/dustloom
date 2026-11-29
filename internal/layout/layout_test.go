package layout

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

// synthetic builds a graph of systems, each a chain of services, with every
// service also calling a shared one in the next system.
func synthetic(systems, perSystem int) ([]Node, []Edge) {
	var nodes []Node
	var edges []Edge
	for s := range systems {
		for i := range perSystem {
			nodes = append(nodes, Node{ID: fmt.Sprintf("s%d-svc%d", s, i), Group: fmt.Sprintf("system-%d", s)})
			index := s*perSystem + i
			if i > 0 {
				edges = append(edges, Edge{From: index - 1, To: index})
			}
			if s+1 < systems && i == perSystem-1 {
				edges = append(edges, Edge{From: index, To: (s + 1) * perSystem})
			}
		}
	}
	return nodes, edges
}

func TestPlaceIsDeterministic(t *testing.T) {
	nodes, edges := synthetic(4, 10)
	if a, b := Place(nodes, edges), Place(nodes, edges); !reflect.DeepEqual(a, b) {
		t.Error("two layouts of the same graph differ")
	}
}

func TestPlaceSmallGraphs(t *testing.T) {
	if got := Place(nil, nil); len(got) != 0 {
		t.Errorf("empty graph = %v", got)
	}
	if got := Place([]Node{{ID: "a"}}, nil); got[0] != (Vec3{}) {
		t.Errorf("single node = %v, want the origin", got[0])
	}
	got := Place([]Node{{ID: "a"}, {ID: "b"}}, []Edge{{0, 1}})
	if d := length(sub(got[0], got[1])); d < 10 {
		t.Errorf("two nodes are %.1f apart", d)
	}
}

// The layout must not be a hairball: no overlapping nodes, linked nodes
// closer than average, and services of one system closer to each other than
// to other systems.
func TestPlaceSpreadsAndClusters(t *testing.T) {
	nodes, edges := synthetic(6, 25)
	start := time.Now()
	pos := Place(nodes, edges)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("layout of %d nodes took %v", len(nodes), elapsed)
	}

	var all, linked, sameGroup, otherGroup float64
	var nAll, nSame, nOther int
	minDist := math.Inf(1)
	for i := range pos {
		if r := length(pos[i]); r > 480 {
			t.Errorf("node %d at radius %.0f, far beyond 420", i, r)
		}
		if z := math.Abs(pos[i][2]); z > 0.06*targetRadius(len(pos))+0.01 {
			t.Errorf("node %d at depth %.1f: the layout must stay flat", i, z)
		}
		for j := i + 1; j < len(pos); j++ {
			d := length(sub(pos[i], pos[j]))
			minDist = math.Min(minDist, d)
			all += d
			nAll++
			if nodes[i].Group == nodes[j].Group {
				sameGroup += d
				nSame++
			} else {
				otherGroup += d
				nOther++
			}
		}
	}
	for _, e := range edges {
		linked += length(sub(pos[e.From], pos[e.To]))
	}
	avg, avgLinked := all/float64(nAll), linked/float64(len(edges))
	avgSame, avgOther := sameGroup/float64(nSame), otherGroup/float64(nOther)
	if minDist < 2 {
		t.Errorf("closest nodes are %.2f apart: overlapping", minDist)
	}
	if avgLinked > avg/2 {
		t.Errorf("linked nodes are %.1f apart on average, all nodes %.1f", avgLinked, avg)
	}
	if avgSame > avgOther*0.7 {
		t.Errorf("same-system nodes are %.1f apart, other systems %.1f: not clustered", avgSame, avgOther)
	}
}

func TestPlaceLargeGraphIsFast(t *testing.T) {
	nodes, edges := synthetic(20, 50)
	start := time.Now()
	Place(nodes, edges)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("layout of %d nodes took %v", len(nodes), elapsed)
	}
}

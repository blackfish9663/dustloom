// Package layout places graph nodes with a deterministic force-directed
// simulation, so the browser only has to draw them. The layout is flat, like a
// map: it is computed in the x-y plane, facing the camera, and each node gets
// a small depth offset so the view still has some depth when rotated.
package layout

import (
	"hash/fnv"
	"math"
	"sort"
)

// Vec3 is a position.
type Vec3 [3]float64

// Node is one node to place. Group, such as the entity's system, pulls nodes
// of the same group together.
type Node struct {
	ID    string
	Group string
}

// Edge connects two nodes by index.
type Edge struct{ From, To int }

// Place returns one position per node. The same input always gives the same
// output. Positions are centered on the origin; the radius grows with the
// square root of the node count, from about 60 to at most 420, and depth (z)
// stays within 6% of the radius.
func Place(nodes []Node, edges []Edge) []Vec3 {
	n := len(nodes)
	pos := make([]Vec3, n)
	if n <= 1 {
		return pos
	}

	// k is the ideal edge length for unit-ish density.
	k := 30.0
	groupCenter := groupCenters(nodes, k*math.Sqrt(float64(n))*1.2)
	for i, node := range nodes {
		center := groupCenter[node.Group]
		jitter := hashVec(node.ID, k*1.5)
		pos[i] = Vec3{center[0] + jitter[0], center[1] + jitter[1], 0}
	}

	iterations := 300
	if n > 300 {
		iterations = 150
	}
	temperature := k * 3
	cool := temperature / float64(iterations+1)
	disp := make([]Vec3, n)
	for iter := 0; iter < iterations; iter++ {
		for i := range disp {
			disp[i] = Vec3{}
		}
		repel(pos, disp, k)
		for _, e := range edges {
			if e.From == e.To {
				continue
			}
			d := sub(pos[e.From], pos[e.To])
			dist := math.Max(length(d), 0.01)
			// Quadratic up close, linear beyond 3k so long edges cannot
			// collapse the layout; edges between groups pull less, so groups
			// stay apart.
			force := dist * dist / k
			if dist > 3*k {
				force = 3 * dist
			}
			if nodes[e.From].Group != nodes[e.To].Group {
				force *= 0.15
			}
			for c := range 2 {
				step := d[c] / dist * force
				disp[e.From][c] -= step
				disp[e.To][c] += step
			}
		}
		// Weak pulls: towards the group's center and towards the origin, so
		// groups stay together and disconnected parts do not drift away.
		for i, node := range nodes {
			center := groupCenter[node.Group]
			for c := range 2 {
				disp[i][c] += (center[c]-pos[i][c])*0.08 - pos[i][c]*0.005
			}
		}
		for i := range pos {
			dist := math.Max(length(disp[i]), 0.01)
			limit := math.Min(dist, temperature)
			for c := range 2 {
				pos[i][c] += disp[i][c] / dist * limit
			}
		}
		temperature -= cool
	}
	return addDepth(nodes, normalize(pos))
}

// addDepth moves each node slightly out of the plane, by a fixed amount per id,
// so the flat layout keeps a little depth when the view is rotated.
func addDepth(nodes []Node, pos []Vec3) []Vec3 {
	depth := 0.06 * targetRadius(len(pos))
	for i, node := range nodes {
		pos[i][2] = math.Round(hashVec(node.ID+"/depth", depth)[0]*100) / 100
	}
	return pos
}

// targetRadius is the radius that 95% of the nodes fall within.
func targetRadius(n int) float64 { return math.Min(420, 40+12*math.Sqrt(float64(n))) }

// repel pushes every pair of nearby nodes apart. Nodes are bucketed in a grid
// of cells 3k wide, and only pairs in neighboring cells interact, which keeps
// large graphs fast.
func repel(pos, disp []Vec3, k float64) {
	cell := 3 * k
	type key [3]int
	grid := map[key][]int{}
	cellOf := func(p Vec3) key {
		return key{int(math.Floor(p[0] / cell)), int(math.Floor(p[1] / cell)), int(math.Floor(p[2] / cell))}
	}
	for i, p := range pos {
		c := cellOf(p)
		grid[c] = append(grid[c], i)
	}
	for i, p := range pos {
		c := cellOf(p)
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for dz := -1; dz <= 1; dz++ {
					for _, j := range grid[key{c[0] + dx, c[1] + dy, c[2] + dz}] {
						if j == i {
							continue
						}
						d := sub(p, pos[j])
						dist := length(d)
						if dist < 0.01 {
							// Identical positions: separate them in a fixed direction.
							d = hashVec(string(rune(i))+"/"+string(rune(j)), 1)
							d[2] = 0
							dist = math.Max(length(d), 0.01)
						}
						force := k * k / dist
						for c := range 2 {
							disp[i][c] += d[c] / dist * force
						}
					}
				}
			}
		}
	}
}

// groupCenters spreads the groups evenly over a disc (a sunflower spiral), in
// sorted order so the result is deterministic.
func groupCenters(nodes []Node, radius float64) map[string]Vec3 {
	var groups []string
	seen := map[string]bool{}
	for _, node := range nodes {
		if !seen[node.Group] {
			seen[node.Group] = true
			groups = append(groups, node.Group)
		}
	}
	sort.Strings(groups)
	centers := map[string]Vec3{}
	if len(groups) == 1 {
		centers[groups[0]] = Vec3{}
		return centers
	}
	golden := math.Pi * (3 - math.Sqrt(5))
	for i, group := range groups {
		r := math.Sqrt((float64(i)+0.5)/float64(len(groups))) * radius
		theta := golden * float64(i)
		centers[group] = Vec3{math.Cos(theta) * r, math.Sin(theta) * r, 0}
	}
	return centers
}

// normalize centers the positions and scales them so that 95% of the nodes
// fall within the target radius. The few beyond it, usually isolated nodes,
// are pulled in to the edge so they cannot shrink everything else.
func normalize(pos []Vec3) []Vec3 {
	var center Vec3
	for _, p := range pos {
		for c := range 3 {
			center[c] += p[c] / float64(len(pos))
		}
	}
	radii := make([]float64, len(pos))
	for i := range pos {
		pos[i] = sub(pos[i], center)
		radii[i] = length(pos[i])
	}
	sorted := append([]float64(nil), radii...)
	sort.Float64s(sorted)
	reference := sorted[int(math.Ceil(0.95*float64(len(sorted))))-1]
	target := targetRadius(len(pos))
	if reference == 0 {
		return pos
	}
	scale := target / reference
	for i := range pos {
		factor := scale
		if radii[i]*scale > target {
			// Beyond the target: place it just outside, keeping its direction.
			factor = (target + 15*math.Log1p(radii[i]*scale-target)) / radii[i]
		}
		for c := range 3 {
			pos[i][c] = math.Round(pos[i][c]*factor*100) / 100
		}
	}
	return pos
}

// hashVec returns a fixed pseudo-random vector with components in [-size, size].
func hashVec(s string, size float64) Vec3 {
	h := fnv.New64a()
	h.Write([]byte(s))
	v := h.Sum64()
	var out Vec3
	for c := range 3 {
		out[c] = (float64(v&0xFFFF)/0xFFFF*2 - 1) * size
		v >>= 16
	}
	return out
}

func sub(a, b Vec3) Vec3 { return Vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func length(v Vec3) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

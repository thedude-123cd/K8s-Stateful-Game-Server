// Package aoi implements the Area-of-Interest spatial hash grid and the
// team-based Fog-of-War filter for 2v2 selective broadcast (anti-cheat step 4).
//
// Rationale (Boulanger, Kienzle & Verbrugge, ACM SIGCOMM NetGames 2006):
// partitioning the arena into cells of size C reduces broadcast scaling from
// O(N^2) to O(N*k). With C >= AoI radius, the 3x3 neighborhood around the
// viewer cell exactly covers the visible circle, so enemy positions outside
// the radius are never serialized (wallhack prevention + bandwidth savings).
package aoi

import "math"

// Entity is the minimal view an entity needs for AoI filtering.
type Entity struct {
	ID   uint32
	Team uint8
	X    float32
	Z    float32
}

// Grid is a 2D spatial hash grid keyed by integer cell coordinates.
type Grid struct {
	cellSize float32
	cells    map[[2]int32][]Entity
}

// NewGrid creates a grid whose cell size equals the given AoI radius so that
// a 3x3 cell neighborhood covers the full visibility circle.
func NewGrid(cellSize float32) *Grid {
	if cellSize <= 0 {
		cellSize = 1
	}
	return &Grid{cellSize: cellSize, cells: make(map[[2]int32][]Entity)}
}

// CellSize returns the grid cell size.
func (g *Grid) CellSize() float32 { return g.cellSize }

// Rebuild clears and re-inserts all entities (called once per server tick).
func (g *Grid) Rebuild(entities []Entity) {
	g.cells = make(map[[2]int32][]Entity, len(entities))
	for _, e := range entities {
		key := g.cellKey(e.X, e.Z)
		g.cells[key] = append(g.cells[key], e)
	}
}

func (g *Grid) cellKey(x, z float32) [2]int32 {
	return [2]int32{int32(math.Floor(float64(x / g.cellSize))), int32(math.Floor(float64(z / g.cellSize)))}
}

// QueryNeighborhood returns entities inside the 3x3 cell neighborhood around
// (x, z) that also lie within the given radius (Euclidean distance check).
func (g *Grid) QueryNeighborhood(x, z, radius float32) []Entity {
	cell := g.cellKey(x, z)
	cx, cz := cell[0], cell[1]
	var out []Entity
	r2 := radius * radius
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			for _, e := range g.cells[[2]int32{cx + dx, cz + dz}] {
				dxe := e.X - x
				dze := e.Z - z
				if dxe*dxe+dze*dze <= r2 {
					out = append(out, e)
				}
			}
		}
	}
	return out
}

// VisibleTo applies Fog-of-War for a viewer: same-team entities are always
// visible (team comms must never be gated by distance), enemy entities only
// within the AoI radius via the spatial grid query. The viewer itself is
// excluded from the result.
func (g *Grid) VisibleTo(viewer Entity, radius float32) []Entity {
	out := make([]Entity, 0, 4)
	// Teammates: unconditional (N is tiny per room; correctness over micro-opt).
	for _, ents := range g.cells {
		for _, e := range ents {
			if e.ID != viewer.ID && e.Team == viewer.Team {
				out = append(out, e)
			}
		}
	}
	// Enemies: spatial-hash filtered to the visibility circle (anti-wallhack).
	for _, e := range g.QueryNeighborhood(viewer.X, viewer.Z, radius) {
		if e.ID != viewer.ID && e.Team != viewer.Team {
			out = append(out, e)
		}
	}
	return out
}

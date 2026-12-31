package aoi

import (
	"sort"
	"testing"
)

func ids(es []Entity) []uint32 {
	out := make([]uint32, 0, len(es))
	for _, e := range es {
		out = append(out, e.ID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func TestTeammateAlwaysVisibleRegardlessOfDistance(t *testing.T) {
	g := NewGrid(35)
	viewer := Entity{ID: 1, Team: 0, X: -55, Z: -55}
	teammate := Entity{ID: 2, Team: 0, X: 55, Z: 55} // 155m away
	g.Rebuild([]Entity{viewer, teammate})
	visible := g.VisibleTo(viewer, 35)
	if len(visible) != 1 || visible[0].ID != 2 {
		t.Fatalf("teammate must always be visible, got %+v", visible)
	}
}

func TestEnemyFilteredByAoIRadius(t *testing.T) {
	g := NewGrid(35)
	viewer := Entity{ID: 1, Team: 0, X: 0, Z: 0}
	nearEnemy := Entity{ID: 2, Team: 1, X: 20, Z: 0} // within 35m
	farEnemy := Entity{ID: 3, Team: 1, X: 100, Z: 0} // outside radius
	g.Rebuild([]Entity{viewer, nearEnemy, farEnemy})
	visible := g.VisibleTo(viewer, 35)
	got := ids(visible)
	want := []uint32{2}
	if len(got) != len(want) {
		t.Fatalf("visible = %v, want %v (wallhack leak?)", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("visible = %v, want %v", got, want)
		}
	}
}

func TestViewerExcludedFromOwnSnapshot(t *testing.T) {
	g := NewGrid(35)
	viewer := Entity{ID: 1, Team: 0, X: 0, Z: 0}
	g.Rebuild([]Entity{viewer})
	if visible := g.VisibleTo(viewer, 35); len(visible) != 0 {
		t.Fatalf("viewer must not see itself, got %+v", visible)
	}
}

func TestGridRebuildReplacesState(t *testing.T) {
	g := NewGrid(10)
	g.Rebuild([]Entity{{ID: 1, X: 0, Z: 0}})
	g.Rebuild([]Entity{{ID: 2, X: 5, Z: 5}})
	near := g.QueryNeighborhood(0, 0, 10)
	if len(near) != 1 || near[0].ID != 2 {
		t.Fatalf("rebuild must replace entities, got %+v", near)
	}
}

func TestQueryNeighborhoodDistanceCheck(t *testing.T) {
	g := NewGrid(10)
	// Entity in an adjacent cell but beyond the radius must be excluded.
	g.Rebuild([]Entity{{ID: 1, X: 14, Z: 0}})
	if out := g.QueryNeighborhood(0, 0, 10); len(out) != 0 {
		t.Fatalf("out-of-radius entity leaked: %+v", out)
	}
	if out := g.QueryNeighborhood(0, 0, 20); len(out) != 1 {
		t.Fatalf("in-radius entity missing: %+v", out)
	}
}

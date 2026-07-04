package navigation_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/world/navigation"
)

func TestGridNavigatorFindsPathAroundBlockedCells(t *testing.T) {
	grid := navigation.NewGridMap(5, 5, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	})

	result := navigation.NewGridNavigator().FindPath(
		grid,
		navigation.Coord{X: 0, Y: 0},
		navigation.Coord{X: 3, Y: 0},
		navigation.Options{},
	)
	if !result.Found {
		t.Fatalf("expected path to be found, got %+v", result)
	}
	if len(result.Path.Points) < 5 {
		t.Fatalf("expected detour path, got %+v", result.Path.Points)
	}
	if result.Path.Points[len(result.Path.Points)-1] != (navigation.Coord{X: 3, Y: 0}) {
		t.Fatalf("expected path to end at target, got %+v", result.Path.Points)
	}
}

func TestGridNavigatorReturnsNotFoundForUnreachableGoal(t *testing.T) {
	grid := navigation.NewGridMap(3, 3, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	})

	result := navigation.NewGridNavigator().FindPath(
		grid,
		navigation.Coord{X: 0, Y: 1},
		navigation.Coord{X: 2, Y: 1},
		navigation.Options{},
	)
	if result.Found {
		t.Fatalf("expected unreachable goal, got %+v", result)
	}
	if result.Reason == "" {
		t.Fatal("expected failure reason")
	}
}

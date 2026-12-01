package queue

import "testing"

func TestStraightTableTriple(t *testing.T) {
	tables := map[string]FloorTable{"a": {PositionX: 0, PositionY: 0}, "b": {PositionX: 50, PositionY: 0}, "c": {PositionX: 100, PositionY: 0}}
	if !straightTableTriple([]string{"a", "b", "c"}, tables) {
		t.Fatal("straight triple accepted")
	}
	if straightTableTriple([]string{"a", "b"}, tables) {
		t.Fatal("pair rejected")
	}
	tables["c"] = FloorTable{PositionX: 0, PositionY: 50}
	if straightTableTriple([]string{"a", "b", "c"}, tables) {
		t.Fatal("L shape rejected")
	}
}

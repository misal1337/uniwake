package main

import (
	"slices"
	"testing"
)

func TestMoveOrder(t *testing.T) {
	list := []string{"Office", "Office", "Home"}
	mixed := []string{"Office", "Home", "Office", "Home"}
	for _, c := range []struct {
		name   string
		groups []string
		i      int
		step   int
		whole  bool
		want   []int
	}{
		{"last group to the top", list, 2, -1, true, []int{2, 0, 1}},
		{"first group down", list, 1, 1, true, []int{2, 0, 1}},
		{"top group can't go up", list, 0, -1, true, nil},
		{"bottom group can't go down", list, 2, 1, true, nil},
		{"alone in its group", list, 2, -1, false, nil},
		{"down within the group", list, 0, 1, false, []int{1, 0, 2}},
		{"not out of the group", list, 1, 1, false, nil},
		{"interleaved: one press, one place", mixed, 2, -1, false, []int{2, 0, 1, 3}},
		{"interleaved: group", mixed, 3, -1, true, []int{1, 3, 0, 2}},
	} {
		if got := moveOrder(c.groups, c.i, c.step, c.whole); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

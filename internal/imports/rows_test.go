package imports

import (
	"fmt"
	"testing"
)

func TestPlace(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		theirs []int64
		linked map[int64]int64
		here   []int64
		want   map[int64]int64
	}{
		"none here":             {[]int64{1, 2}, nil, nil, map[int64]int64{1: 0, 2: 0}},
		"one each":              {[]int64{1}, nil, []int64{50}, map[int64]int64{1: 50}},
		"two there":             {[]int64{1, 2}, nil, []int64{50}, map[int64]int64{1: 0, 2: 0}},
		"two here":              {[]int64{1}, nil, []int64{50, 51}, map[int64]int64{1: 0}},
		"two each":              {[]int64{1, 2}, nil, []int64{50, 51}, map[int64]int64{1: 0, 2: 0}},
		"linked":                {[]int64{1, 2}, map[int64]int64{2: 40}, nil, map[int64]int64{1: 0, 2: 40}},
		"one left on each side": {[]int64{1, 2}, map[int64]int64{2: 40}, []int64{50}, map[int64]int64{1: 50, 2: 40}},
	} {
		if got := place(c.theirs, c.linked, c.here); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

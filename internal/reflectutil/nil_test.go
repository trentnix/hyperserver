package reflectutil

import "testing"

func TestIsNil(t *testing.T) {
	for _, v := range []any{nil, (*int)(nil), (func())(nil), []int(nil), map[int]int(nil), (chan int)(nil)} {
		if !IsNil(v) {
			t.Errorf("missed nil %T", v)
		}
	}
	for _, v := range []any{0, "", struct{}{}, new(int), func() {}, []int{}, map[int]int{}, make(chan int)} {
		if IsNil(v) {
			t.Errorf("rejected non-nil %T", v)
		}
	}
}

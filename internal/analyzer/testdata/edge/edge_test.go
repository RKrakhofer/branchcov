package edge

import "testing"

func TestEdge(t *testing.T) {
	if got := EmptyElse(1); got != 1 {
		t.Fatalf("EmptyElse(1) = %d", got)
	}
	if got := TaglessSwitch(1); got != 1 {
		t.Fatalf("TaglessSwitch(1) = %d", got)
	}
	if got := EmptySwitch(1); got != 0 {
		t.Fatalf("EmptySwitch(1) = %d", got)
	}
	if got := EmptyCase(1); got != 1 {
		t.Fatalf("EmptyCase(1) = %d", got)
	}
	if got := EmptyCase(2); got != 0 {
		t.Fatalf("EmptyCase(2) = %d", got)
	}
	if got := AssignTypeSwitch(1); got != "int 1" {
		t.Fatalf("AssignTypeSwitch(1) = %q", got)
	}
	if got := ExprTypeSwitch(1); got != "int" {
		t.Fatalf("ExprTypeSwitch(1) = %q", got)
	}
	if got := SelectDefault(nil); got != 0 {
		t.Fatalf("SelectDefault = %d", got)
	}
}

func TestEdgeSecondFile(t *testing.T) {
	if got := Second(1); got != 1 {
		t.Fatalf("Second(1) = %d", got)
	}
	if got := Total([]int{1, 2}); got != 3 {
		t.Fatalf("Total = %d", got)
	}
}

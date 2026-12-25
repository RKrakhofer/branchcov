package sample

import "testing"

func TestClassify(t *testing.T) {
	if got := Classify(-1); got != "negative" {
		t.Fatalf("Classify(-1) = %q", got)
	}
	// Classify(1) is never called: the "condition false" outcome of the
	// if statement stays uncovered.
}

func TestGrading(t *testing.T) {
	if got := Grading(10); got != "failed" {
		t.Fatalf("Grading(10) = %q", got)
	}
	if got := Grading(-1); got != "invalid" {
		t.Fatalf("Grading(-1) = %q", got)
	}
	// Grading(100) is never called: the "else" outcome stays uncovered.
}

func TestSum(t *testing.T) {
	if got := Sum([]int{1, 2, 3}); got != 6 {
		t.Fatalf("Sum = %d", got)
	}
}

func TestCount(t *testing.T) {
	if got := Count(3); got != 3 {
		t.Fatalf("Count = %d", got)
	}
}

func TestKind(t *testing.T) {
	if got := Kind("a"); got != "A" {
		t.Fatalf("Kind(a) = %q", got)
	}
	// Kind("b") and Kind("z") are never called: the second case clause and
	// the "no clause matched" outcome stay uncovered.
}

func TestKindWithDefault(t *testing.T) {
	if got := KindWithDefault("z"); got != "D" {
		t.Fatalf("KindWithDefault(z) = %q", got)
	}
	// KindWithDefault("a") is never called: the first case clause stays
	// uncovered.
}

func TestDescribe(t *testing.T) {
	if got := Describe(1); got != "int" {
		t.Fatalf("Describe(1) = %q", got)
	}
	// Describe("x") is never called: the second case clause and the
	// "no clause matched" outcome stay uncovered.
}

func TestRender(t *testing.T) {
	// out is unbuffered and has no receiver: the send case of the select
	// is never ready, so the select deterministically takes the receive
	// case. A buffered out would make both cases ready and the select
	// would pick one at random (flaky test, flaky coverage profile).
	out := make(chan string)
	in := make(chan string, 1)
	in <- "payload"
	if got := Render(out, in); got != "payload" {
		t.Fatalf("Render = %q", got)
	}
	// The send case of the select is never taken.
}

func TestName(t *testing.T) {
	if got := Name("world"); got != "hello world" {
		t.Fatalf("Name = %q", got)
	}
}

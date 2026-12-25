// Package sample contains small functions that cover the branch kinds the
// analyzer has to understand: if/else, else-if, for, range, switch, type
// switch and select.
//
// The test file sample_test.go intentionally does not exercise every path so
// that the analyzer has uncovered branch outcomes to report.
package sample

import "fmt"

// Classify returns a label for n.
func Classify(n int) string {
	if n < 0 {
		return "negative"
	}
	return "non-negative"
}

// Grading returns the grade for a score.
func Grading(score int) string {
	if score < 0 {
		return "invalid"
	} else if score < 50 {
		return "failed"
	} else {
		return "passed"
	}
}

// Sum adds up all numbers.
func Sum(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

// Count counts up to n.
func Count(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		c++
	}
	return c
}

// Kind maps a key to a name.
func Kind(k string) string {
	switch k {
	case "a":
		return "A"
	case "b":
		return "B"
	}
	return "?"
}

// KindWithDefault maps a key to a name, with a fallback.
func KindWithDefault(k string) string {
	switch k {
	case "a":
		return "A"
	default:
		return "D"
	}
}

// Describe returns the type name of v.
func Describe(v any) string {
	switch v.(type) {
	case int:
		return "int"
	case string:
		return "string"
	}
	return "?"
}

// Render waits for the first of two channels.
func Render(out chan<- string, in <-chan string) string {
	select {
	case s := <-in:
		return s
	case out <- "ping":
		return "sent"
	}
}

// Name renders a greeting.
func Name(name string) string {
	return fmt.Sprintf("hello %s", name)
}

// Package edge contains constructs that are unusual but valid Go. They are
// used to verify how the analyzer deals with empty bodies, switches without a
// tag, type switches in both spellings and selects with a default clause.
package edge

import "strconv"

// EmptyBody has an if statement with an empty body.
func EmptyBody(n int) {
	if n > 0 {
	}
}

// EmptyElse has an if statement with an empty else branch.
func EmptyElse(n int) int {
	if n > 0 {
		return 1
	} else {
	}
	return 0
}

// TaglessSwitch has a switch without a tag.
func TaglessSwitch(n int) int {
	switch {
	case n > 0:
		return 1
	default:
		return 0
	}
}

// EmptySwitch has a switch without any clause.
func EmptySwitch(n int) int {
	switch n {
	}
	return 0
}

// EmptyCase has a switch with an empty case body.
func EmptyCase(n int) int {
	switch n {
	case 1:
	default:
		return 0
	}
	return 1
}

// AssignTypeSwitch spells the type switch with an assignment.
func AssignTypeSwitch(v any) string {
	switch x := v.(type) {
	case int:
		return "int " + strconv.Itoa(x)
	case string:
		return "string " + x
	default:
		return "?"
	}
}

// ExprTypeSwitch spells the type switch with an expression.
func ExprTypeSwitch(v any) string {
	switch v.(type) {
	case int:
		return "int"
	}
	return "?"
}

// SelectDefault has a select with a default clause.
func SelectDefault(c chan int) int {
	select {
	case v := <-c:
		return v
	default:
		return 0
	}
}

// SelectSend has a select with a send clause and a default clause.
func SelectSend(c chan<- int, v int) {
	select {
	case c <- v:
	default:
	}
}

// EmptyRange has a range loop with an empty body.
func EmptyRange(nums []int) {
	for range nums {
	}
}

// SelectExpr has a select with a receive without an assignment.
func SelectExpr(c chan int) int {
	select {
	case <-c:
		return 1
	default:
		return 0
	}
}

// IndexCase has a switch with an index expression as case value.
func IndexCase(nums []int, n int) int {
	switch nums[n] {
	case 1:
		return 1
	}
	return 0
}

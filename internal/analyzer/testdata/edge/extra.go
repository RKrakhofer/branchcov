package edge

// Second lives in a second file, so the report has to be sorted by file name.
func Second(n int) int {
	if n > 0 {
		return 1
	}
	return 0
}

// Total sums a slice.
func Total(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

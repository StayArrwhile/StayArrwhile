package indexers

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

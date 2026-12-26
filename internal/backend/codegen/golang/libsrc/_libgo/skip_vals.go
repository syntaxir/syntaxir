package libgo

// The elements that the walks of skip-run sites collect. The elements are generic in their type: the
// parser keeps the elements of a walk in the type its values have (skip_runs_lib.go and
// skip_runs_engine.go hold the fields of the walks and records, and the chunked lists that the records
// share).

// walkVals are the elements that a walk collected (vals), whose list the end of the walk makes. placed
// reports that the walk placed its list, so that the records of the walk share it.
type walkVals[T any] struct {
	vals   []T
	placed bool
}

// endVals returns the list of the values of a walk that ended that did not place its list: a copy of
// vals in storage that alloc makes; it then drops vals.
func endVals[T any](wv *walkVals[T], alloc func(int) []T) []T {
	kids := alloc(len(wv.vals))
	copy(kids, wv.vals)
	clear(wv.vals)
	wv.vals = wv.vals[:0]
	return kids
}

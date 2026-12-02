package libgo

// dataOf returns a pointer to a copy of d, for building nodes in tests in one expression.
func dataOf(d Data) *Data { return &d }

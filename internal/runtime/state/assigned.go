package state

// assigned is what the slot of a string variable holds once an assignment of a Document parse bound
// it: the value, and the stamp of the assignment, which no other assignment of the Document's memo
// shares (MemoTable.assign). The key of a rule that only a Document memoizes holds it, so that a lookup
// finds an entry only under the values of the same assignments, at a constant cost per variable
// (identEqual). Reading the variable reads the value (Env.Get); a slot that holds a plain string holds
// the initial value of the variable.
//
// id is the number of the value in the table of interned strings of the Document's memo
// (MemoTable.intern) when a threshold rule reads the variable (SharedProgram.interns), and 0
// otherwise: the key of a threshold rule holds it (interned), so that a lookup finds the entry of an
// equal string whatever assignment bound it, at a constant cost per variable too.
type assigned struct {
	s     string
	stamp uint64
	id    uint64
}

// interned is what the key of a threshold rule holds in a Document parse for a string variable: the
// number of the string in the table of interned strings of the Document's memo. Two keys hold the
// same number exactly when the strings are equal, so the evaluations of the rule from one start are
// those of the combinations of the values of its variables, not of the assignments that bound them
// (design record 097).
type interned uint64

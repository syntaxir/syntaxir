package print

import (
	"slices"
	"unicode/utf8"
)

// The families of numbered functions that the printer declares in the package of a parser and whose
// names no other rule sets apart from locals: a name is the family and a number.
//
// A local shadows a declaration of the package with its name, so the two never share a family. The
// numbered locals are those of the lowered functions: a single letter or cut (Exec IR), and t with at
// most a few letters (Action IR, action.LocalName, and the registers of typed-lowering). A numbered
// function therefore has a prefix that does not start with t and is not one of those letters or cut.
// TestGeneratedNamesApart checks the families that generated parsers hold.
const (
	// convFuncs convert values of the typed library to a public Go type, and convListFuncs lists of them.
	convFuncs     = "conv"
	convListFuncs = "convList"
	// backFuncs convert public values to those of the typed library, and backRangedFuncs do with the ranges
	// that a field holds.
	backFuncs       = "back"
	backRangedFuncs = "backRanged"
	// rangesFuncs append the ranges of the lists and tuples in a value.
	rangesFuncs = "ranges"
	// invokeFuncs invoke a typed rule without its memo, and actionFuncs are the actions of typed rules
	// (ruleFunc and typedAction).
	invokeFuncs = "inv"
	actionFuncs = "act"
)

// ordinaryHelperName reports whether the library has an Ordinary form of the method name, which
// a parser without budget controls and Documents calls instead (the library writes them by hand).
func ordinaryHelperName(name string) bool {
	switch name {
	case "NewNode", "NewTerminal", "NewBranch", "NewMatch", "Peek", "HasChar", "MatchLiteral", "MatchLiteralReplacement", "MatchLiteralFold", "MatchAny",
		"AtEnd", "AtLineStart", "AtLineEnd":
		return true
	}
	return false
}

// tracedHelperName reports whether the library has a Traced form of the read name, which records
// the examined end of a stream read, for the traced Node bodies (the library writes them by hand).
func tracedHelperName(name string) bool {
	switch name {
	case "Peek", "HasChar", "MatchLiteral", "MatchLiteralReplacement", "MatchLiteralFold", "AtLineEnd":
		return true
	}
	return false
}

// logicalHelperName reports whether the library has a Logical form of the read name, which counts
// the input it advances over as logical compute units.
func logicalHelperName(name string) bool {
	switch name {
	case "MatchLiteral", "MatchLiteralReplacement", "MatchLiteralFold", "MatchAny":
		return true
	}
	return false
}

// literalMatcher names the library method that matches the literal text without folding, before
// helper selects its form for the body: a literal that has U+FFFD also matches an invalid byte of
// the input in bytes, which only the comparison of its characters one by one finds, so it has a
// method of its own and the method of every other literal fails where the input does not hold its
// text.
func literalMatcher(text string) string {
	if slices.Contains([]rune(text), utf8.RuneError) {
		return "MatchLiteralReplacement"
	}
	return "MatchLiteral"
}

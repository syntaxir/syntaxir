package print

import (
	"slices"
	"unicode/utf8"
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

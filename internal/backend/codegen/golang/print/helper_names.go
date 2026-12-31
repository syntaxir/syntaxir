package print

import (
	"slices"
	"unicode/utf8"
)

// The families of numbered functions that the printer declares in the package of a parser and whose
// names no other rule sets apart from locals: a name is the family and a number.
//
// A local shadows a declaration of the package with its name, so the two never share a family. The
// numbered locals are x, v, k, cut and act (the lowerings to Exec IR), from (fastFn.takeValue), names
// that start with t (tv, tfirst; Action IR, action.LocalName, the registers of typed-lowering and the
// results of actions), lm, lr and ls (the lists that typed-lowering gathers), and f and a (parameters
// that the printer numbers). A family of this table is therefore a word of three or more letters that
// starts with neither t nor l and is none of cut, act and from.
//
// The helpers of plain string nodes are the numbered functions outside this table that start with t:
// strHelper names them tstr0, tlit0, tread0, tcell0, toff0 and tbox0, and no local has one of these
// prefixes. TestGeneratedNamesApart compares every declaration with the locals, and reads this table: a
// case must print each family of it.
//
// The helpers named after a type of the grammar are apart from these and from one another by their
// form: a prefix that starts with t, then _ and masks that start with a lowercase letter, then the type,
// whose name starts with an uppercase letter and ends the helper's name (staticCtor.name, elemCtorName,
// strHelper, joinHelper).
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
	actionFuncs = "action"
	// fastRuleFuncs are the functions of the fast tier that call a rule, and fastBodyFuncs those of its body
	// (fastRuleFunc and fastBodyFunc). fastTypedFuncs are those of the fast tier of the typed table that call a
	// rule. fastSkipFuncs are those of skipped calls (fastSkipFunc).
	fastRuleFuncs  = "fast"
	fastBodyFuncs  = "fastBody"
	fastSkipFuncs  = "fastSkip"
	fastTypedFuncs = "fastTyped"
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

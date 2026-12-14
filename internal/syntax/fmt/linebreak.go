package fmt

import "strings"

// breaksLine reports whether the formatted text s of an expression, a type, an action or the
// comments before one holds a line break outside every delimiter that it opens with a token of
// the statement after it: a token of s, or, when more is set, the tokens that follow s in its
// statement. A line break is a line terminator, a line comment, which ends its line, or a block
// comment over several lines, which the lexer reads as a line break. Such a break ends the
// statement that s stands in, so the caller writes s in parentheses, where it may span lines. A
// break with nothing of the statement after it ends the statement where it ends anyway, as a
// comment at the end of a line does. The parser builds layout only with the line breaks that the
// syntax allows, so this holds only of layout built by hand.
//
// s is text that this package wrote, so it is read as the formatter writes it: a string literal
// is quoted, and a "[" directly after a name, ")" or "]" opens an index or the arguments of a
// type, "[]" is the list type prefix, and any other "[" begins a character class, which ends at
// its first "]" that is not escaped.
func breaksLine(s string, more bool) bool {
	depth := 0
	broken := false // a line break outside the delimiters, with no token after it yet
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			continue
		case c == '\n' || c == '\r':
			broken = broken || depth == 0
			continue
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			broken = broken || depth == 0 // the comment ends its line
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
			i-- // the line terminator is read next
			continue
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			nested := 0
			for ; i+1 < len(s); i++ {
				switch {
				case s[i] == '/' && s[i+1] == '*':
					nested++
					i++
				case s[i] == '*' && s[i+1] == '/':
					nested--
					i++
				case s[i] == '\n' || s[i] == '\r':
					broken = broken || depth == 0
				}
				if nested == 0 {
					break
				}
			}
			continue
		}
		// c begins a token of s.
		if broken {
			return true
		}
		switch c {
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '(', '{':
			depth++
		case ')', '}', ']':
			if depth > 0 {
				depth--
			}
		case '[':
			switch {
			case i+1 < len(s) && s[i+1] == ']':
				i++
			case i > 0 && (isNameByte(s[i-1]) || s[i-1] == ')' || s[i-1] == ']'):
				depth++
			default:
				for i++; i < len(s) && s[i] != ']'; i++ {
					if s[i] == '\\' {
						i++
					}
				}
			}
		}
	}
	return broken && more
}

// leadEnd returns the offset in s of its first token, after the white space and comments before it.
func leadEnd(s string) int {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r':
		case strings.HasPrefix(s[i:], "//"):
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
			i--
		case strings.HasPrefix(s[i:], "/*"):
			nested := 0
			for ; i+1 < len(s); i++ {
				if s[i] == '/' && s[i+1] == '*' {
					nested++
					i++
				} else if s[i] == '*' && s[i+1] == '/' {
					nested--
					i++
				}
				if nested == 0 {
					break
				}
			}
		default:
			return i
		}
	}
	return len(s)
}

func isNameByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

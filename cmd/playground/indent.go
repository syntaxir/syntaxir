package main

import (
	"bytes"
	"fmt"
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// outputSizeError reports a tree whose JSON is larger than maxJSONBytes.
func outputSizeError() error {
	return fmt.Errorf("output too large: more than %d bytes of JSON", maxJSONBytes)
}

// cappedBuffer is a buffer that refuses to grow past maxJSONBytes.
type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxJSONBytes {
		return 0, outputSizeError()
	}
	return b.Buffer.Write(p)
}

// treeJSON returns the JSON of the tree n as sxir parse prints it, without the final newline, or an
// error when it is larger than maxJSONBytes. It writes the JSON with Node.WriteJSON, which keeps its
// own stack, and indents it in a loop: an indented json.Encoder reformats the output of a marshaler
// recursively, once per level, which the browser's stack cannot hold for a deep tree.
func treeJSON(n value.Node) (string, error) {
	var compact cappedBuffer
	if err := n.WriteJSON(&compact); err != nil {
		return "", err
	}
	return indentJSON(compact.Bytes())
}

// indentJSON indents the compact JSON text src with two spaces, as json.Indent does, up to
// maxJSONBytes: the indentation grows with the depth.
func indentJSON(src []byte) (string, error) {
	var b strings.Builder
	level := 0
	newline := func() {
		b.WriteByte('\n')
		for range level {
			b.WriteString("  ")
		}
	}
	inString := false
	for i := 0; i < len(src); i++ {
		if b.Len() > maxJSONBytes {
			return "", outputSizeError()
		}
		c := src[i]
		if inString {
			b.WriteByte(c)
			switch c {
			case '\\':
				i++
				b.WriteByte(src[i])
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
			b.WriteByte(c)
		case '{', '[':
			b.WriteByte(c)
			// An empty object or array stays on one line. The closing bytes are those after the
			// opening ones by two, in ASCII.
			if i+1 < len(src) && src[i+1] == c+2 {
				i++
				b.WriteByte(src[i])
				continue
			}
			level++
			newline()
		case '}', ']':
			level--
			newline()
			b.WriteByte(c)
		case ',':
			b.WriteByte(c)
			newline()
		case ':':
			b.WriteString(": ")
		default:
			b.WriteByte(c)
		}
	}
	if b.Len() > maxJSONBytes {
		return "", outputSizeError()
	}
	return b.String(), nil
}

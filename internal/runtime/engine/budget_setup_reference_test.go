//go:build sxir_budget_controls_reference

package engine

import (
	"context"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestBudgetSetupReferenceAdmission(t *testing.T) {
	t.Parallel()
	for _, omitted := range []bool{false, true} {
		for _, backend := range []Backend{Bytecode, BytecodeIterative} {
			for _, api := range []string{"batch", "document", "stream"} {
				prog := mustCompile(t, codegentest.Records)
				if omitted {
					// The module of Documents serves every parse, Documents and traced parses included.
					prog = moduleProgram(prog.DocumentModule())
				}
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				callbacks := 0
				o := ParseOptions{Backend: backend, Context: ctx, Trace: func(TraceEvent) { callbacks++ }}
				reader := &statetest.StreamReader{Text: "#records\na=1\n", OnRead: func() { callbacks++ }}
				var n value.Node
				var d *document.Document
				var err error
				switch api {
				case "batch":
					n, err = prog.ParseWith("main", "#records\na=1\n", o)
				case "document":
					d, err = prog.NewDocumentWith("main", "#records\na=1\n", o)
				case "stream":
					err = prog.ParseStreamWith("main", reader, func(value.Node) error { callbacks++; return nil }, o)
				}
				if err == nil || !strings.Contains(err.Error(), "reference build") || n.IsValid() || d != nil || callbacks != 0 || reader.Offset != 0 || prog.preparedVM(Bytecode) != nil || prog.preparedVM(BytecodeIterative) != nil || prog.rec != nil {
					t.Fatalf("omitted=%t backend=%s api=%s error=%v callbacks=%d readeroffset=%d vm=%p ivm=%p rec=%p", omitted, backend, api, err, callbacks, reader.Offset, prog.preparedVM(Bytecode), prog.preparedVM(BytecodeIterative), prog.rec)
				}
			}
		}
	}
}

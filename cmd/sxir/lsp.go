package main

import (
	"errors"
	"flag"
	"io"
	"runtime/debug"
	"strings"

	"syntaxir.dev/sxir/internal/lsp/sxirls"
)

// lspCmd runs the language server on standard input and output until the client exits.
func lspCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("lsp", flag.ContinueOnError)
	// Language clients often pass --stdio; standard input and output are the only transport.
	fs.Bool("stdio", true, "communicate over standard input and output (the only transport)")
	var recovery recoveryFlags
	recovery.register(fs)
	// Clients also pass flags of their own (such as --clientProcessId=N), so every argument but a
	// request for help and the recovery flags is ignored.
	known, err := lspArgs(args)
	if err != nil {
		return err
	}
	if err := fs.Parse(known); err != nil {
		return err
	}
	version := "(unknown)"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}
	return sxirls.Serve(stdin, stdout, version, sxirls.Recovery{MissingTokens: int(recovery.missingTokens), NoRecovery: recovery.noRecovery})
}

// lspArgs returns the arguments of args that sxir lsp reads: a request for help and the recovery
// flags, in the forms that the flag package accepts, with the value of -missing-tokens.
func lspArgs(args []string) ([]string, error) {
	var known []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "-help" || a == "--help" {
			return []string{a}, nil
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimPrefix(a[1:], "-"), "=")
		switch name {
		case "no-recovery":
			known = append(known, a)
		case "missing-tokens":
			known = append(known, a)
			if !hasValue {
				if i+1 == len(args) {
					return nil, errors.New("flag needs an argument: -missing-tokens")
				}
				i++
				known = append(known, args[i])
			}
		}
	}
	return known, nil
}

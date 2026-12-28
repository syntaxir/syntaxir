package probe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"syntaxir.dev/sxir/internal/driver/result"
)

// SettingsProbeModule is the import path of the generated package that the program
// internal/bench/settingsprobe imports. A parser that the program measures is generated with it as
// its module, and BuildSettingsProbe supplies the package by an overlay.
const SettingsProbeModule = "syntaxir.dev/sxir/internal/bench/settingsprobe/gen"

// The APIs that the program internal/bench/settingsprobe can call, by the names that its option -api
// and its reports use. The ones with the suffix -bytes pass WithUnit(Bytes).
var settingsProbeAPIs = map[string]string{
	"parse-value":       "func(in string) error { _, err := gen.ParseValue(in); return err }",
	"parse":             "func(in string) error { _, err := gen.Parse(in); return err }",
	"recognize":         "func(in string) error { return gen.Recognize(in) }",
	"parse-value-bytes": "func(in string) error { _, err := gen.ParseValue(in, gen.WithUnit(gen.Bytes)); return err }",
	"parse-bytes":       "func(in string) error { _, err := gen.Parse(in, gen.WithUnit(gen.Bytes)); return err }",
	"recognize-bytes":   "func(in string) error { return gen.Recognize(in, gen.WithUnit(gen.Bytes)) }",
	// The variants of the hand-lowered prototype of design record 102 (internal/bench/typedproto/json).
	"parse-value-lowered":        "func(in string) error { _, err := gen.ParseValueLowered(in); return err }",
	"parse-value-skeleton":       "func(in string) error { _, err := gen.ParseValueSkeleton(in); return err }",
	"parse-value-lowered-bytes":  "func(in string) error { _, err := gen.ParseValueLowered(in, gen.WithUnit(gen.Bytes)); return err }",
	"parse-value-skeleton-bytes": "func(in string) error { _, err := gen.ParseValueSkeleton(in, gen.WithUnit(gen.Bytes)); return err }",
}

// settingsProbeAPIsSource is the file apis.go of internal/bench/settingsprobe for a parser with the
// APIs apis.
func settingsProbeAPIsSource(apis []string) (string, error) {
	var b strings.Builder
	b.WriteString("//go:build sxir_settingsprobe\n\npackage main\n\nimport gen \"" + SettingsProbeModule + "\"\n\n")
	b.WriteString("func parseValue(in string) (any, error) { return gen.ParseValue(in) }\n\n")
	b.WriteString("var apis = map[string]func(string) error{\n")
	for _, a := range apis {
		fn, ok := settingsProbeAPIs[a]
		if !ok {
			return "", fmt.Errorf("settingsprobe has no API %q", a)
		}
		fmt.Fprintf(&b, "\t%q: %s,\n", a, fn)
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// BuildSettingsProbe builds the program internal/bench/settingsprobe of the repository at root for
// the generated Go files files, generated with the module SettingsProbeModule, so that it calls the
// APIs apis of the parser. It writes the parser and the overlay under dir and returns the path of
// the program, which it builds stripped, so that the size of the binary differs from another's only
// by the parser. env is added to the environment of go build.
func BuildSettingsProbe(root, dir string, env []string, files []result.File, apis []string) (string, error) {
	pkg := filepath.Join(root, "internal", "bench", "settingsprobe")
	replace := map[string]string{}
	for _, f := range files {
		p := filepath.Join(dir, "gen", filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			return "", err
		}
		replace[filepath.Join(pkg, "gen", filepath.FromSlash(f.Path))] = p
	}
	src, err := settingsProbeAPIsSource(apis)
	if err != nil {
		return "", err
	}
	apisPath := filepath.Join(dir, "apis.go")
	if err := os.WriteFile(apisPath, []byte(src), 0o644); err != nil {
		return "", err
	}
	replace[filepath.Join(pkg, "apis.go")] = apisPath
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	ovPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(ovPath, overlay, 0o644); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "settingsprobe")
	if _, err := ExecOut(root, env, "go", "build", "-p", "1", "-tags", "sxir_settingsprobe", "-trimpath", "-ldflags=-s -w",
		"-overlay", ovPath, "-o", bin, "./internal/bench/settingsprobe"); err != nil {
		return "", err
	}
	return bin, nil
}

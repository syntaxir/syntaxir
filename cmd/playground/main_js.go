//go:build js && wasm

package main

import "syscall/js"

func init() {
	// In WebAssembly, Go function calls nest on the stack of the JavaScript engine, which is much
	// smaller than a goroutine's: a parse that nests too deeply, or the recursive encoding of a deep
	// tree, overflows it and stops the program. The smallest stack measured with testdata/stackprobe.mjs
	// is that of a Web Worker of WebKit 18.4, which overflowed at about 750 nested recursive rule calls
	// with the closure backend and at trees nested about 710 levels deep; Chromium and Firefox hold
	// more. The limits leave a margin of two, because a rule call takes more stack in rules with more
	// deeply nested expressions. See docs/design/records/016-web-site-and-playground.md.
	maxDepth = 350
	maxTreeDepth = 350
}

func main() {
	api := js.Global().Get("Object").New()
	for _, method := range []string{"compile", "parse", "format", "generate", "version"} {
		api.Set(method, js.FuncOf(func(this js.Value, args []js.Value) any {
			var req string
			if len(args) > 0 && args[0].Type() == js.TypeString {
				req = args[0].String()
			}
			return string(handle(method, []byte(req)))
		}))
	}
	js.Global().Set("sxir", api)
	// Tell a loader that is waiting for the API that it is ready.
	if ready := js.Global().Get("sxirReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}

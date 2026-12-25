//go:build js && wasm

package main

import (
	"context"
	"syscall/js"
)

func init() {
	// In WebAssembly, Go function calls nest on the stack of the JavaScript engine, which is much
	// smaller than a goroutine's: a parse that nests too deeply overflows it and stops the program.
	// The closure and bytecode backends recurse once or more per rule call. The smallest stack
	// measured with testdata/stackprobe.mjs is that of a Web Worker of WebKit 18.4; for the example
	// grammars it holds at least 1.9 times maxDepth on bytecode, the playground's default, and 1.4
	// times on closure, both lowest for chains of prefix or right-associative operators in the
	// left-recursive calculator. A rule call takes no more stack on bytecode in a rule with more deeply nested
	// expressions; on closure it does, so such a rule can overflow below the limit there, after which
	// the page restarts the worker. Trees are encoded without recursion; maxTreeDepth bounds the size
	// of the indented JSON and of the page's view. See
	// docs/design/records/016-web-site-and-playground.md.
	maxDepth = 350
	maxTreeDepth = 350
}

// yield returns control to JavaScript and resumes the parse from a message that it posts to itself,
// so that the events queued before it, such as a call of cancel, have their turn. A message is used
// because browsers delay a timer that is set from another timer by several milliseconds, and each
// call makes its own channel because Node delivers all the messages of one channel, including those
// posted meanwhile, before it runs a timer.
func yield() {
	channel := js.Global().Get("MessageChannel").New()
	port1, port2 := channel.Get("port1"), channel.Get("port2")
	resume := make(chan struct{}, 1)
	onmessage := js.FuncOf(func(this js.Value, args []js.Value) any {
		resume <- struct{}{}
		return nil
	})
	defer func() {
		port1.Call("close")
		port2.Call("close")
		onmessage.Release()
	}()
	port1.Set("onmessage", onmessage)
	port2.Call("postMessage", 0)
	<-resume
}

// parsing are the methods that parse: they return a promise, and cancel stops the one that runs.
var parsing = []string{"parse", "trace", "profile", "stream", "documentOpen", "documentEdit"}

func main() {
	api := js.Global().Get("Object").New()
	request := func(args []js.Value) []byte {
		if len(args) > 0 && args[0].Type() == js.TypeString {
			return []byte(args[0].String())
		}
		return nil
	}
	// cancel cancels the parse that is running; it is nil when none is.
	var cancel context.CancelFunc
	busy := func() any { return string(errorResponse(errBusy)) }
	for _, method := range []string{"compile", "documentClose", "format", "generate", "version"} {
		api.Set(method, js.FuncOf(func(this js.Value, args []js.Value) any {
			if cancel != nil {
				return busy()
			}
			return string(handle(context.Background(), method, request(args)))
		}))
	}
	for _, method := range parsing {
		api.Set(method, js.FuncOf(func(this js.Value, args []js.Value) any {
			req := request(args)
			var executor js.Func
			executor = js.FuncOf(func(this js.Value, promise []js.Value) any {
				resolve := promise[0]
				if cancel != nil {
					resolve.Invoke(busy())
					return nil
				}
				ctx, stop := context.WithCancel(context.Background())
				cancel = stop
				// The parse runs on a goroutine, so that it can block: that returns control to
				// JavaScript, which can then call cancel. It starts from a message, not inside this
				// call: an overflow of the JavaScript stack then ends as an uncaught error, which the
				// worker reports, and the parse has the whole stack.
				go func() {
					yield()
					resp := handle(newYieldContext(ctx, yield), method, req)
					cancel = nil
					stop()
					resolve.Invoke(string(resp))
				}()
				return nil
			})
			defer executor.Release()
			return js.Global().Get("Promise").New(executor)
		}))
	}
	api.Set("cancel", js.FuncOf(func(this js.Value, args []js.Value) any {
		if cancel != nil {
			cancel()
		}
		return "{}"
	}))
	js.Global().Set("sxir", api)
	// Tell a loader that is waiting for the API that it is ready.
	if ready := js.Global().Get("sxirReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}

//go:build js && wasm

// WebAssembly entry point; compiled only for GOOS=js GOARCH=wasm, where
// cli.go is excluded. It exposes the converter to JavaScript as:
//
//	const output = await convertEPUB(input) // input, output: Uint8Array

package main

import (
	"fmt"
	"syscall/js"
)

func main() {
	// Put our function on the JS global object (window in a browser).
	js.Global().Set("convertEPUB", js.FuncOf(jsConvert))

	// Block forever. If main returned, the Go program would exit and every
	// later call from JavaScript would fail with "Go program has already exited".
	select {}
}

// jsConvert is called from JavaScript with one Uint8Array holding the bytes of
// an .epub file. It returns a Promise that resolves to a Uint8Array with the
// converted .epub, or rejects with an Error.
func jsConvert(this js.Value, args []js.Value) (result any) {
	// A Go panic here would crash the whole Go program, and the page would
	// need a reload. Turn any panic into a rejected Promise instead.
	defer func() {
		if r := recover(); r != nil {
			result = rejectedPromise(fmt.Sprintf("internal error: %v", r))
		}
	}()

	if len(args) != 1 || !args[0].InstanceOf(js.Global().Get("Uint8Array")) {
		return rejectedPromise("convertEPUB expects exactly one Uint8Array argument")
	}

	// JS memory and Go memory are separate, so bytes have to be copied across.
	input := make([]byte, args[0].Length())
	js.CopyBytesToGo(input, args[0])

	output, err := convertEPUB(input)
	if err != nil {
		return rejectedPromise(err.Error())
	}

	// And copied back: allocate a JS Uint8Array and fill it from Go.
	jsOutput := js.Global().Get("Uint8Array").New(len(output))
	js.CopyBytesToJS(jsOutput, output)

	return js.Global().Get("Promise").Call("resolve", jsOutput)
}

// rejectedPromise returns a JS Promise rejected with new Error(msg).
func rejectedPromise(msg string) js.Value {
	jsErr := js.Global().Get("Error").New(msg)
	return js.Global().Get("Promise").Call("reject", jsErr)
}

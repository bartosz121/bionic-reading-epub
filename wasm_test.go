//go:build js && wasm

package main

import (
	"errors"
	"syscall/js"
	"testing"
	"time"
)

// await waits for a JS Promise to settle and returns its value or error.
//
// It works by attaching Go callbacks with promise.then(onOK, onErr) and
// waiting on a channel. Blocking is fine here, in the test goroutine; it would
// deadlock inside a js.FuncOf callback, which runs on the JS event loop.
func await(t *testing.T, promise js.Value) (js.Value, error) {
	t.Helper()
	type outcome struct {
		value js.Value
		err   error
	}
	done := make(chan outcome, 1)

	onOK := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- outcome{value: args[0]}
		return nil
	})
	onErr := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- outcome{err: errors.New(args[0].Get("message").String())}
		return nil
	})
	defer onOK.Release() // free the JS-side wrappers once we're done
	defer onErr.Release()

	promise.Call("then", onOK, onErr)
	o := <-done
	return o.value, o.err
}

// toJSBytes copies a Go byte slice into a new JS Uint8Array.
func toJSBytes(b []byte) js.Value {
	arr := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(arr, b)
	return arr
}

func TestJSConvert(t *testing.T) {
	input := makeZip(t, []zipEntry{
		{"mimetype", "application/epub+zip"},
		{"OEBPS/ch1.xhtml", testChapter},
	})

	value, err := await(t, jsConvert(js.Undefined(), []js.Value{toJSBytes(input)}).(js.Value))
	if err != nil {
		t.Fatalf("promise rejected: %v", err)
	}
	if !value.InstanceOf(js.Global().Get("Uint8Array")) {
		t.Fatalf("resolved with %s, want Uint8Array", value.Type())
	}

	output := make([]byte, value.Length())
	js.CopyBytesToGo(output, value)
	entries, _ := readZip(t, output)
	if len(entries) != 2 || entries[1].content != testChapterBionic {
		t.Errorf("unexpected output EPUB contents: %q", entries)
	}
}

func TestJSConvertRejects(t *testing.T) {
	tests := []struct {
		name string
		args []js.Value
	}{
		{"no arguments", nil},
		{"two arguments", []js.Value{toJSBytes(nil), toJSBytes(nil)}},
		{"a string instead of bytes", []js.Value{js.ValueOf("book.epub")}},
		{"bytes that are not a zip", []js.Value{toJSBytes([]byte("not a zip"))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := await(t, jsConvert(js.Undefined(), tt.args).(js.Value))
			if err == nil {
				t.Error("promise resolved, want rejection")
			}
		})
	}
}

func TestMainRegistersGlobal(t *testing.T) {
	// main() blocks forever, so run it in the background and check its effect.
	go main()
	for range 100 {
		if js.Global().Get("convertEPUB").Type() == js.TypeFunction {
			return
		}
		time.Sleep(time.Millisecond) // let the main goroutine run
	}
	t.Fatal("main did not register a global convertEPUB function")
}

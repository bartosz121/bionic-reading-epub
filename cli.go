//go:build !js

// CLI entrypoint;
// it is compiled for every target EXCEPT JavaScript/WebAssembly, where wasm.go
// provides main() instead

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run implements the CLI:
//
//	bionic-reading-epub <input.epub> [output.epub]
//
// If output is omitted it defaults to "<input>-bionic.epub" next to the input.
// It returns an error instead of exiting, so it can be tested.
func run(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: bionic-reading-epub <input.epub> [output.epub]")
	}

	in := args[0]
	out := strings.TrimSuffix(in, filepath.Ext(in)) + "-bionic.epub"
	if len(args) == 2 {
		out = args[1]
	}

	// Refuse to overwrite the original book by accident.
	if filepath.Clean(in) == filepath.Clean(out) {
		return fmt.Errorf("output %q would overwrite the input", out)
	}

	input, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	output, err := convertEPUB(input)
	if err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if err := os.WriteFile(out, output, 0o644); err != nil {
		return err
	}

	fmt.Printf("%s -> %s\n", in, out)
	return nil
}

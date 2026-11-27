//go:build !js

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTestEPUB writes a minimal EPUB into dir and returns its path.
func writeTestEPUB(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "book.epub")
	data := makeZip(t, []zipEntry{
		{"mimetype", "application/epub+zip"},
		{"OEBPS/ch1.xhtml", testChapter},
	})
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// assertConvertedEPUB checks that the file at p is our converted test EPUB.
func assertConvertedEPUB(t *testing.T, p string) {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("output file not written: %v", err)
	}
	entries, _ := readZip(t, data)
	if len(entries) != 2 || entries[1].content != testChapterBionic {
		t.Errorf("unexpected output EPUB contents: %q", entries)
	}
}

func TestRunExplicitOutput(t *testing.T) {
	dir := t.TempDir() // a fresh directory, deleted automatically after the test
	in := writeTestEPUB(t, dir)
	out := filepath.Join(dir, "custom.epub")

	if err := run([]string{in, out}); err != nil {
		t.Fatalf("run: %v", err)
	}
	assertConvertedEPUB(t, out)
}

func TestRunDefaultOutput(t *testing.T) {
	dir := t.TempDir()
	in := writeTestEPUB(t, dir)

	if err := run([]string{in}); err != nil {
		t.Fatalf("run: %v", err)
	}
	assertConvertedEPUB(t, filepath.Join(dir, "book-bionic.epub"))
}

func TestRunErrors(t *testing.T) {
	dir := t.TempDir()
	in := writeTestEPUB(t, dir)
	notEPUB := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notEPUB, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
	}{
		{"no arguments", nil},
		{"too many arguments", []string{in, "a.epub", "b.epub"}},
		{"output overwrites input", []string{in, in}},
		{"output overwrites input (unclean path)", []string{in, filepath.Join(dir, ".", "book.epub")}},
		{"missing input file", []string{filepath.Join(dir, "missing.epub")}},
		{"input is not an EPUB", []string{notEPUB}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := run(tt.args); err == nil {
				t.Errorf("run(%q) returned no error", tt.args)
			}
		})
	}

	// The original must survive the "overwrite" attempts untouched.
	original, _ := os.ReadFile(in)
	if entries, _ := readZip(t, original); entries[1].content != testChapter {
		t.Error("input file was modified")
	}
}

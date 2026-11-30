package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

// assertWellFormed fails the test if s is not well-formed XML. It is our
// safety net: whatever we do to a chapter, an e-reader must still parse it.
func assertWellFormed(t *testing.T, s string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(s))
	d.Entity = xml.HTMLEntity // accept &nbsp; and friends, like real EPUBs use
	for {
		_, err := d.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("output is not well-formed XML: %v\n%s", err, s)
		}
	}
}

func TestBoldLength(t *testing.T) {
	tests := []struct {
		n, want int
	}{
		{0, 0},
		{1, 1}, {2, 1}, {3, 1}, // short words: a single bold letter
		{4, 2},
		{5, 2}, {6, 3}, {7, 3}, {10, 4}, {11, 5}, // ceil(n * 0.4)
	}
	for _, tt := range tests {
		if got := boldLength(tt.n); got != tt.want {
			t.Errorf("boldLength(%d) = %d, want %d", tt.n, got, tt.want)
		}
	}
}

func TestBionicWord(t *testing.T) {
	tests := []struct {
		word, want string
	}{
		{"", ""},
		{"a", "<b>a</b>"},
		{"the", "<b>t</b>he"},
		{"book", "<b>bo</b>ok"},
		{"reading", "<b>rea</b>ding"},
		{"żółw", "<b>żó</b>łw"}, // multi-byte letters must not be cut in half
	}
	for _, tt := range tests {
		if got := bionicWord(tt.word); got != tt.want {
			t.Errorf("bionicWord(%q) = %q, want %q", tt.word, got, tt.want)
		}
	}
}

func TestBionicText(t *testing.T) {
	tests := []struct {
		text, want string
	}{
		{"", ""},
		{"   \n", "   \n"},
		{"2026!", "2026!"}, // digits and punctuation are not bolded
		{"Tom ran.", "<b>T</b>om <b>r</b>an."},
		{"Tom &amp; Jerry", "<b>T</b>om &amp; <b>Je</b>rry"},            // named entity kept intact
		{"Don&#8217;t", "<b>D</b>on&#8217;<b>t</b>"},                    // numeric entity kept intact
		{"A & B", "<b>A</b> & <b>B</b>"},                                // stray '&' is just a character
		{"Zażółć gęślą jaźń", "<b>Zaż</b>ółć <b>gę</b>ślą <b>ja</b>źń"}, // Polish letters
	}
	for _, tt := range tests {
		if got := bionicText(tt.text); got != tt.want {
			t.Errorf("bionicText(%q)\n got: %q\nwant: %q", tt.text, got, tt.want)
		}
	}
}

func TestMarkupEnd(t *testing.T) {
	tests := []struct {
		doc        string
		wantMarkup string // the part markupEnd should cut out, starting at index 0
	}{
		{`<p>Hello`, `<p>`},
		{`<p class="x">Hello`, `<p class="x">`},
		{`<img alt="a > b"/> after`, `<img alt="a > b"/>`},   // '>' inside double quotes
		{`<img alt='a > b'/> after`, `<img alt='a > b'/>`},   // '>' inside single quotes
		{`<p title="it's">x`, `<p title="it's">`},            // other quote type inside quotes
		{`<!-- <p> --> after`, `<!-- <p> -->`},               // tags inside comments
		{`<![CDATA[ a > b ]]> after`, `<![CDATA[ a > b ]]>`}, // '>' inside CDATA
		{`<?xml version="1.0"?> after`, `<?xml version="1.0"?>`},
		{`<p class="never closed`, `<p class="never closed`}, // broken: rest of doc
		{`<!-- never closed`, `<!-- never closed`},
	}
	for _, tt := range tests {
		end := markupEnd(tt.doc, 0)
		if got := tt.doc[:end]; got != tt.wantMarkup {
			t.Errorf("markupEnd(%q) cut %q, want %q", tt.doc, got, tt.wantMarkup)
		}
	}

	// markupEnd must also work when the '<' is not at the start of doc.
	doc := `Hello <b>world</b>`
	if end := markupEnd(doc, 6); doc[6:end] != "<b>" {
		t.Errorf("markupEnd at offset 6 cut %q, want %q", doc[6:end], "<b>")
	}
}

func TestParseTag(t *testing.T) {
	tests := []struct {
		tag               string
		name              string
		closing, selfClos bool
	}{
		{`<p>`, "p", false, false},
		{`<p class="x">`, "p", false, false},
		{`</p>`, "p", true, false},
		{`<br/>`, "br", false, true},
		{`<script src="a.js" />`, "script", false, true},
		{`<HEAD>`, "head", false, false},
		{`<svg:svg xmlns:svg="x">`, "svg", false, false},
		{`</svg:svg>`, "svg", true, false},
		{"<style\ntype=\"text/css\">", "style", false, false},
		{`<!-- comment -->`, "", false, false},
		{`<![CDATA[ x ]]>`, "", false, false},
		{`<?xml version="1.0"?>`, "", false, false},
		{`<!DOCTYPE html>`, "", false, false},
	}
	for _, tt := range tests {
		name, closing, selfClos := parseTag(tt.tag)
		if name != tt.name || closing != tt.closing || selfClos != tt.selfClos {
			t.Errorf("parseTag(%q) = (%q, %v, %v), want (%q, %v, %v)",
				tt.tag, name, closing, selfClos, tt.name, tt.closing, tt.selfClos)
		}
	}
}

func TestTransformXHTML(t *testing.T) {
	tests := []struct {
		name, doc, want string
	}{
		{
			name: "full chapter: head is skipped, body is bolded",
			doc: `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter One</title></head>
<body><p class="x">Hello world</p></body></html>`,
			want: `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter One</title></head>
<body><p class="x"><b>He</b>llo <b>wo</b>rld</p></body></html>`,
		},
		{
			name: "nested skipped elements",
			doc:  `<head><style>p { color: red }</style><title>Title</title></head><p>Text</p>`,
			want: `<head><style>p { color: red }</style><title>Title</title></head><p><b>Te</b>xt</p>`,
		},
		{
			name: "self-closing script does not stop bolding",
			doc:  `<p>One</p><script src="a.js"/><p>Two</p>`,
			want: `<p><b>O</b>ne</p><script src="a.js"/><p><b>T</b>wo</p>`,
		},
		{
			name: "svg text is skipped",
			doc:  `<p>Before</p><svg><text>Label</text></svg><p>After</p>`,
			want: `<p><b>Bef</b>ore</p><svg><text>Label</text></svg><p><b>Af</b>ter</p>`,
		},
		{
			name: "code block is skipped, annotations after it are bolded",
			doc:  "<pre class=\"code-area\">class Tokenizer:\n    def encode(self, text): <span class=\"aframe-location\"/> #1\n        return ids</pre><div>#1 Stores the vocabulary</div>",
			want: "<pre class=\"code-area\">class Tokenizer:\n    def encode(self, text): <span class=\"aframe-location\"/> #1\n        return ids</pre><div>#1 <b>Sto</b>res <b>t</b>he <b>voca</b>bulary</div>",
		},
		{
			name: "inline code inside a paragraph is skipped",
			doc:  `<p>Call the <code>encode</code> method</p>`,
			want: `<p><b>Ca</b>ll <b>t</b>he <code>encode</code> <b>met</b>hod</p>`,
		},
		{
			name: "code nested in pre is skipped",
			doc:  `<pre><code>print(text)</code> done</pre><p>Text</p>`,
			want: `<pre><code>print(text)</code> done</pre><p><b>Te</b>xt</p>`,
		},
		{
			name: "attributes and comments are untouched",
			doc:  `<p title="Some title"><!-- a comment -->Word</p>`,
			want: `<p title="Some title"><!-- a comment --><b>Wo</b>rd</p>`,
		},
		{
			name: "inline tags inside a paragraph",
			doc:  `<p>An <i>italic</i> word</p>`,
			want: `<p><b>A</b>n <i><b>ita</b>lic</i> <b>wo</b>rd</p>`,
		},
		{
			name: "stray closing tag does not break skip counting",
			doc:  `</head><p>Text</p>`,
			want: `</head><p><b>Te</b>xt</p>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := transformXHTML(tt.doc)
			if got != tt.want {
				t.Errorf("\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestTransformXHTMLStaysWellFormed(t *testing.T) {
	doc := `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title>Test</title><style>p > span { color: red }</style></head>
<body>
  <h1 id="c1">Chapter&nbsp;1</h1>
  <p>Tom &amp; Jerry don&#8217;t like <a href="x.xhtml?a=1&amp;b=2">links</a>.</p>
  <img alt="a > b" src="pic.png"/>
  <p>Zażółć gęślą jaźń<br/>second line</p>
  <svg xmlns="http://www.w3.org/2000/svg"><text>Label</text></svg>
</body>
</html>`
	assertWellFormed(t, doc) // sanity check: the input itself is valid
	assertWellFormed(t, transformXHTML(doc))
}

// zipEntry is one file inside a test ZIP archive.
type zipEntry struct {
	name, content string
}

// makeZip builds a ZIP archive in memory from entries, in the given order.
// The name "mimetype" is stored uncompressed, like a real EPUB would.
func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		method := zip.Deflate
		if e.name == "mimetype" {
			method = zip.Store
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// readZip opens a ZIP archive from bytes and returns its entries in order,
// plus the raw *zip.File list for inspecting headers (compression method).
func readZip(t *testing.T, data []byte) ([]zipEntry, []*zip.File) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("output is not a valid zip: %v", err)
	}
	var entries []zipEntry
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, zipEntry{f.Name, string(content)})
	}
	return entries, zr.File
}

const testChapter = `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter</title></head>
<body><p>Hello world</p></body></html>`

const testChapterBionic = `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter</title></head>
<body><p><b>He</b>llo <b>wo</b>rld</p></body></html>`

func TestConvertEPUB(t *testing.T) {
	input := makeZip(t, []zipEntry{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<container><rootfiles/></container>`},
		{"OEBPS/content.opf", `<package><title>My Book</title></package>`},
		{"OEBPS/style.css", `p { margin: 0 }`},
		{"OEBPS/ch1.xhtml", testChapter},
		{"OEBPS/CH2.HTML", `<p>Second</p>`}, // extension check is case-insensitive
		{"OEBPS/img/pic.png", "\x89PNG\r\n\x1a\n binary data"},
	})

	output, err := convertEPUB(input)
	if err != nil {
		t.Fatalf("convertEPUB: %v", err)
	}
	entries, files := readZip(t, output)

	want := []zipEntry{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<container><rootfiles/></container>`},  // .xml: untouched
		{"OEBPS/content.opf", `<package><title>My Book</title></package>`}, // .opf: untouched
		{"OEBPS/style.css", `p { margin: 0 }`},
		{"OEBPS/ch1.xhtml", testChapterBionic},
		{"OEBPS/CH2.HTML", `<p><b>Sec</b>ond</p>`},
		{"OEBPS/img/pic.png", "\x89PNG\r\n\x1a\n binary data"}, // binary: byte-for-byte
	}
	if len(entries) != len(want) {
		t.Fatalf("got %d files, want %d: %v", len(entries), len(want), entries)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("file %d:\n got: %q\nwant: %q", i, entries[i], want[i])
		}
	}

	if files[0].Method != zip.Store {
		t.Errorf("mimetype is compressed (method %d), must be stored", files[0].Method)
	}
}

func TestConvertEPUBMovesMimetypeFirst(t *testing.T) {
	// A sloppy EPUB where mimetype is not the first entry.
	input := makeZip(t, []zipEntry{
		{"OEBPS/ch1.xhtml", `<p>Hi</p>`},
		{"mimetype", "application/epub+zip"},
	})
	output, err := convertEPUB(input)
	if err != nil {
		t.Fatalf("convertEPUB: %v", err)
	}
	entries, files := readZip(t, output)

	if len(entries) != 2 {
		t.Fatalf("got %d files, want 2 (mimetype must not be duplicated): %v", len(entries), entries)
	}
	if entries[0].name != "mimetype" || files[0].Method != zip.Store {
		t.Errorf("first entry = %q (method %d), want uncompressed mimetype", entries[0].name, files[0].Method)
	}
}

func TestConvertEPUBInvalidInput(t *testing.T) {
	for _, input := range [][]byte{nil, []byte("this is not a zip file")} {
		if _, err := convertEPUB(input); err == nil {
			t.Errorf("convertEPUB(%q) returned no error", input)
		}
	}
}

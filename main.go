package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// boldLength returns how many leading letters of a word with n letters
// should be bolded.
//
// Short words get a single bold letter (bolding 2 of 3 letters would make
// almost the whole word bold, which defeats the purpose). Longer words get
// roughly 40% of their letters bolded, rounded up.
func boldLength(n int) int {
	switch {
	case n <= 0:
		return 0
	case n <= 3:
		return 1
	case n == 4:
		return 2
	default:
		// (n*4 + 9) / 10 is integer math for ceil(n * 0.4) without floats.
		return (n*4 + 9) / 10
	}
}

// bionicWord wraps the leading letters of a single word in <b> tags,
// e.g. "reading" -> "<b>rea</b>ding".
//
// The word must contain only letters (no spaces, punctuation or markup);
// splitting text into such words is the job of the caller.
func bionicWord(word string) string {
	// Convert to runes so we count characters, not bytes.
	// "żółw" is 7 bytes in UTF-8 but 4 runes (letters).
	runes := []rune(word)

	k := boldLength(len(runes))
	if k == 0 {
		return word
	}

	return "<b>" + string(runes[:k]) + "</b>" + string(runes[k:])
}

// bionicText applies bionic reading to a piece of raw XHTML text, i.e. the
// text found *between* tags, such as "Tom &amp; Jerry ran.".
//
// It walks the text one rune at a time and sorts what it sees into three kinds:
//   - an entity (&amp;, &#8217;, ...): copied verbatim, never split or bolded
//   - a run of letters (a word):       passed to bionicWord
//   - anything else (space, digit, punctuation): copied verbatim
func bionicText(text string) string {
	var out strings.Builder
	// Each bolded word adds 7 bytes ("<b></b>"), so reserve some extra room
	// up front to avoid repeated re-allocations while writing.
	out.Grow(len(text) + len(text)/2)

	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])

		switch {
		case r == '&':
			// Find the ';' that ends the entity. If there is none nearby the
			// '&' is malformed, so treat it as a single ordinary character.
			end := strings.IndexByte(text[i:], ';')
			if end == -1 || end > 32 {
				end = 0
			}
			out.WriteString(text[i : i+end+1])
			i += end + 1

		case unicode.IsLetter(r):
			// Consume letters until the word ends, then bold the whole word.
			start := i
			for i < len(text) {
				r, size := utf8.DecodeRuneInString(text[i:])
				if !unicode.IsLetter(r) {
					break
				}
				i += size
			}
			out.WriteString(bionicWord(text[start:i]))

		default:
			out.WriteString(text[i : i+size])
			i += size
		}
	}

	return out.String()
}

// markupEnd is given a document and the index i of a '<' in it, and returns
// the index just past the end of the markup that starts there.
//
// It understands the different kinds of markup found in XHTML:
//
//	<!-- comment -->        ends at "-->"
//	<![CDATA[ raw data ]]>  ends at "]]>"
//	<?xml version="1.0"?>   ends at "?>"
//	<p title="a > b">       ends at the first '>' that is NOT inside quotes
//
// If the markup is never closed (a broken file), it returns len(doc), so the
// rest of the document is treated as markup and left untouched.
func markupEnd(doc string, i int) int {
	rest := doc[i:]

	// Special constructs with their own fixed terminators.
	for _, d := range []struct{ open, close string }{
		{"<!--", "-->"},
		{"<![CDATA[", "]]>"},
		{"<?", "?>"},
	} {
		if strings.HasPrefix(rest, d.open) {
			j := strings.Index(rest[len(d.open):], d.close)
			if j == -1 {
				return len(doc)
			}
			return i + len(d.open) + j + len(d.close)
		}
	}

	// Ordinary tag: scan for '>', skipping over quoted attribute values.
	var quote byte // 0 when outside quotes, otherwise the quote char we're in
	for j := i + 1; j < len(doc); j++ {
		c := doc[j]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0 // closing quote found
			}
		case c == '"' || c == '\'':
			quote = c // opening quote found
		case c == '>':
			return j + 1
		}
	}
	return len(doc)
}

// parseTag inspects one piece of markup (as cut out by markupEnd) and reports
// the element name and whether it is a closing or self-closing tag:
//
//	<p class="x">  -> "p",     closing=false, selfClosing=false
//	</p>           -> "p",     closing=true,  selfClosing=false
//	<br/>          -> "br",    closing=false, selfClosing=true
//	<svg:svg>      -> "svg"    (namespace prefix dropped)
//	<!-- ... -->   -> ""       (comments, CDATA, <?xml?>, <!DOCTYPE> have no name)
func parseTag(tag string) (name string, closing, selfClosing bool) {
	s := strings.TrimPrefix(tag, "<")

	if strings.HasPrefix(s, "/") {
		closing = true
		s = s[1:]
	}

	// Comments, CDATA, processing instructions and DOCTYPE are not elements.
	if s == "" || s[0] == '!' || s[0] == '?' {
		return "", false, false
	}

	selfClosing = strings.HasSuffix(tag, "/>")

	// The name ends at the first whitespace, '/' or '>'.
	end := strings.IndexAny(s, " \t\r\n/>")
	if end == -1 {
		end = len(s)
	}
	name = s[:end]

	// Drop a namespace prefix, so <svg:svg> and <svg> are treated the same.
	if k := strings.LastIndexByte(name, ':'); k != -1 {
		name = name[k+1:]
	}

	return strings.ToLower(name), closing, selfClosing
}

// skipElements lists elements whose text must never be bolded:
//   - head:          metadata (<title> etc.), not visible book text
//   - script, style: code and CSS; inserting <b> would break them
//   - svg, math:     <b> is not a valid child there and would break rendering
//   - pre, code, kbd, samp, tt: program code, commands and output; bolding
//     parts of identifiers like "self" or "__init__" only makes them harder
//     to read. This covers both code blocks (<pre>) and inline code.
var skipElements = map[string]bool{
	"head":   true,
	"script": true,
	"style":  true,
	"svg":    true,
	"math":   true,
	"pre":    true,
	"code":   true,
	"kbd":    true,
	"samp":   true,
	"tt":     true,
}

// transformXHTML applies bionic reading to a whole XHTML document (one
// chapter). Markup is copied byte-for-byte; only text between tags that is
// not inside a skipped element is passed through bionicText.
func transformXHTML(doc string) string {
	var out strings.Builder
	out.Grow(len(doc) + len(doc)/2)

	// How many skipped elements we are currently inside. A counter (rather
	// than a bool) handles nesting: <head><style>...</style></head> goes
	// 1 -> 2 -> 1 -> 0, and we only bold again once it is back at 0.
	skipDepth := 0

	for i := 0; i < len(doc); {
		if doc[i] == '<' {
			// Markup: copy it unchanged, then update skipDepth if needed.
			end := markupEnd(doc, i)
			tag := doc[i:end]
			out.WriteString(tag)
			i = end

			name, closing, selfClosing := parseTag(tag)
			if skipElements[name] && !selfClosing {
				if closing {
					skipDepth = max(skipDepth-1, 0) // never below 0, even on broken input
				} else {
					skipDepth++
				}
			}
			continue
		}

		// Text: runs until the next '<' (or the end of the document).
		end := strings.IndexByte(doc[i:], '<')
		if end == -1 {
			end = len(doc)
		} else {
			end += i // IndexByte searched doc[i:], so convert back to a doc index
		}

		text := doc[i:end]
		if skipDepth == 0 {
			text = bionicText(text)
		}
		out.WriteString(text)
		i = end
	}

	return out.String()
}

// convertEPUB takes the bytes of an .epub file and returns the bytes of a new
// .epub in which every XHTML/HTML content document has been converted to
// bionic reading. All other files (images, CSS, fonts, metadata) are copied
// unchanged.
func convertEPUB(input []byte) ([]byte, error) {
	// zip.NewReader needs random access (io.ReaderAt) plus the total size,
	// because a ZIP's table of contents is stored at the END of the file.
	zr, err := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		return nil, fmt.Errorf("not a valid EPUB (zip) file: %w", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// EPUB rule: the first file in the archive must be "mimetype", stored
	// without compression, containing exactly "application/epub+zip".
	// Readers check this to recognise the file as an EPUB, so we always write
	// it ourselves first (which also fixes inputs that got it wrong).
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(w, "application/epub+zip"); err != nil {
		return nil, err
	}

	for _, f := range zr.File {
		if f.Name == "mimetype" {
			continue // already written above
		}

		switch strings.ToLower(path.Ext(f.Name)) {
		case ".xhtml", ".html", ".htm":
			// A content document: read it, transform it, write it back.
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}

			w, err := zw.CreateHeader(&zip.FileHeader{
				Name:     f.Name,
				Method:   zip.Deflate,
				Modified: f.Modified,
			})
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}
			if _, err := io.WriteString(w, transformXHTML(string(data))); err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}

		default:
			// Anything else: copy the compressed bytes as-is, without
			// decompressing and recompressing them. Fast and lossless.
			if err := zw.Copy(f); err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}
		}
	}

	// Close writes the ZIP's table of contents (the "central directory").
	// Forgetting it produces a corrupt archive, so its error matters too.
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

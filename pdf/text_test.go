package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/benoitkugler/pdf/model"
	"github.com/benoitkugler/webrender/backend"
	"github.com/benoitkugler/webrender/text"
	tu "github.com/benoitkugler/webrender/utils/testutils"
	"github.com/go-text/typesetting/font"
)

type testFontWithoutSize struct{}

func (testFontWithoutSize) Origin() text.FontOrigin {
	return text.FontOrigin(font.FontID{File: "font-file"})
}

func (testFontWithoutSize) Description() backend.FontDescription {
	return backend.FontDescription{
		Family: "NotoSerif",
		Style:  text.FSty_Normal,
		Weight: 100,
	}
}

func TestNewFontDescriptorHash(t *testing.T) {
	f := pdfFont{FontChars: &backend.FontChars{Cmap: make(map[backend.GID][]rune)}}
	backendFont := testFontWithoutSize{}.Description()
	desc := f.newFontDescriptor(testFontWithoutSize{}, &model.FontFile{})

	hash := md5.Sum(fmt.Append(nil, backendFont.Family, backendFont.Style, backendFont.Weight))
	expectedFontName := model.ObjName(string(hex.EncodeToString(hash[:])) + "+NotoSerif")
	if desc.FontName != expectedFontName {
		t.Fatalf("expected font name %q, got %q", expectedFontName, desc.FontName)
	}
	if strings.Contains(string(desc.FontName), "size") {
		t.Fatalf("font name should not depend on the removed size field: %q", desc.FontName)
	}
}

func TestEmbedFontOnce(t *testing.T) {
	defer tu.CaptureLogs().AssertNoLogs(t)

	// Font used in several text boxes, embedded once
	doc := htmlToModel(t, `
	<style>p { font-family: weasyprint; font-size: 12px }</style>
	<p>abc</p>
	<p>def</p>
	<p>ghi</p>
  `)
	fonts := map[*model.FontDict]bool{}
	for _, page := range doc.Catalog.Pages.Flatten() {
		for _, font := range page.Resources.Font {
			fonts[font] = true
		}
	}
	if len(fonts) != 1 {
		t.Fatalf("expected 1 font, got %d", len(fonts))
	}
}

func TestOnlyOneFontFileIncluded(t *testing.T) {
	htmlContent := `
	<html>
		<head>
		<style>
			body { font-family: sans-serif; }
			.small { font-size: 12px; }
			.large { font-size: 32px; }
		</style>
		</head>
		<body>
			<p class="small">Hello <span>world</span></p>
			<p class="large">Hello again</p>
			<p>Another <span>node</span> with text</p>
			<div>One more line of text</div>
		</body>
	</html>`

	pdfDoc := htmlToModel(t, htmlContent)

	var rendered bytes.Buffer
	tu.AssertNoErr(t, pdfDoc.Write(&rendered, nil))

	// FontFile, FontFile2 or FontFile3 references embedded font-file streams.
	fontFileReference := regexp.MustCompile(`/FontFile[23]?\s+(\d+)\s+0\s+R`)
	matches := fontFileReference.FindAllStringSubmatch(rendered.String(), -1)

	embeddedFontFiles := make(map[string]bool)
	for _, match := range matches {
		embeddedFontFiles[match[1]] = true
	}

	if len(embeddedFontFiles) != 1 {
		t.Fatalf("font file included %d times; want exactly once", len(embeddedFontFiles))
	}
}

func TestCIDWidths(t *testing.T) {
	input := map[backend.GID]backend.GlyphExtents{
		2: {Width: 10},
		3: {Width: 11},
		4: {Width: 5},
		8: {Width: 13},
		6: {Width: 0},
		9: {Width: 11},
	}
	expected := []model.CIDWidth{
		model.CIDWidthArray{Start: 2, W: []model.Fl{10, 11, 5}},
		model.CIDWidthArray{Start: 6, W: []model.Fl{0}},
		model.CIDWidthArray{Start: 8, W: []model.Fl{13, 11}},
	}
	if got := cidWidths(input); !reflect.DeepEqual(got, expected) {
		t.Fatalf("expected %v, got %v", expected, got)
	}
}

func TestFontFileCompressed(t *testing.T) {
	content, err := os.ReadFile("../resources_test/weasyprint.otf")
	tu.AssertNoErr(t, err)

	fs := newFontFile(backend.FontDescription{}, pdfFont{FontChars: &backend.FontChars{}}, content)
	if !reflect.DeepEqual(fs.Filter, model.Filters{{Name: model.Flate}}) {
		t.Fatalf("expected a compressed font file, got filter %v", fs.Filter)
	}
	r, err := zlib.NewReader(bytes.NewReader(fs.Content))
	tu.AssertNoErr(t, err)
	decoded, err := io.ReadAll(r)
	tu.AssertNoErr(t, err)
	if !bytes.Equal(decoded, content) {
		t.Fatal("font file content changed")
	}
}

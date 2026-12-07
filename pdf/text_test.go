package pdf

import (
	"bytes"
	"compress/zlib"
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/benoitkugler/pdf/model"
	"github.com/benoitkugler/webrender/backend"
	tu "github.com/benoitkugler/webrender/utils/testutils"
)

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

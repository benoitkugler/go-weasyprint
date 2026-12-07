// Package pdf implements the backend needed to draw a document, using github.com/benoitkugler/pdf.
package pdf

import (
	"fmt"
	"sort"
	"strings"

	"github.com/benoitkugler/pdf/model"
	"github.com/benoitkugler/webrender/backend"
	"github.com/benoitkugler/webrender/text"
	"github.com/benoitkugler/webrender/utils"
)

var (
	_ backend.Document = (*Output)(nil)
	_ backend.Page     = (*outputPage)(nil)
)

// may be set to false when debugging
const compressStreams = true

type fontContent struct {
	content []byte
	// bitmap fonts are not supported by PDF readers
	isSupported bool
}

// fontKey identifies a font by value, so that equal fonts
// share one PDF font even when they are distinct [backend.Font] values
// (the go-text engine creates a new one for each run of text).
type fontKey struct {
	origin text.FontOrigin
	desc   backend.FontDescription
}

func newFontKey(font backend.Font) fontKey {
	return fontKey{origin: font.Origin(), desc: font.Description()}
}

type cache struct {
	// global shared cache for image content
	images map[int]*model.XObjectImage

	// global shared cache for fonts
	fonts map[fontKey]pdfFont

	// global shared cache for font files.
	// The same face may be used at different sizes
	// and we don't want to duplicate the font file
	fontFiles map[text.FontOrigin]fontContent
}

func newCache() cache {
	return cache{
		images:    make(map[int]*model.XObjectImage),
		fonts:     make(map[fontKey]pdfFont),
		fontFiles: make(map[text.FontOrigin]fontContent),
	}
}

// Output implements backend.Output
type Output struct {
	// global map for files embedded in the PDF
	// and used in file annotations
	embeddedFiles map[string]*model.FileSpec

	cache cache

	document model.Document

	// temporary content, will be copied in the document (see `finalize`)
	pages []*outputPage
}

func NewOutput() *Output {
	out := Output{
		embeddedFiles: make(map[string]*model.FileSpec),
		cache:         newCache(),
	}
	return &out
}

func (c *Output) AddPage(left, top, right, bottom fl) backend.Page {
	out := newContextPage(left, top, right, bottom, c.embeddedFiles, c.cache)
	c.pages = append(c.pages, out)
	return out
}

func (s *Output) SetMetadata(producer string, meta utils.DocumentMetadata) {
	s.document.Trailer.Info.Title = meta.Title
	s.document.Trailer.Info.Subject = meta.Description
	s.document.Trailer.Info.Creator = meta.Generator
	s.document.Trailer.Info.Author = strings.Join(meta.Authors, ", ")
	s.document.Trailer.Info.Keywords = strings.Join(meta.Keywords, ", ")
	s.document.Trailer.Info.Producer = producer
	s.document.Trailer.Info.CreationDate = meta.Created
	s.document.Trailer.Info.ModDate = meta.Modified
}

func (c *Output) CreateAnchors(anchors [][]backend.Anchor) {
	// pages have been processed, meaning that len(anchors) == len(c.pages)

	var names []model.NameToDest
	for i, l := range anchors {
		page := c.pages[i]
		for _, anchor := range l {
			names = append(names, model.NameToDest{
				Name: model.DestinationString(anchor.Name),
				Destination: model.DestinationExplicitIntern{
					Page: &page.page,
					Location: model.DestinationLocationXYZ{
						Left: model.ObjFloat(anchor.X),
						Top:  model.ObjFloat(anchor.Y),
					},
				},
			})
		}
	}

	sort.Slice(names, func(i, j int) bool { return names[i].Name < names[j].Name })

	c.document.Catalog.Names.Dests.Names = names
}

// embedded files

func newFileSpec(a backend.Attachment) *model.FileSpec {
	stream := model.NewCompressedStream(a.Content)
	fs := &model.FileSpec{
		UF:   a.Title,
		Desc: a.Description,
		EF: &model.EmbeddedFileStream{
			Stream: stream,
		},
	}
	fs.EF.Params.SetChecksumAndSize(a.Content)
	return fs
}

// Add global attachments to the file, which are compressed using FlateDecode filter
func (c *Output) SetAttachments(as []backend.Attachment) {
	var files model.EmbeddedFileTree
	for i, a := range as {
		fs := newFileSpec(a)
		files = append(files, model.NameToFile{
			Name:     fmt.Sprintf("attachement_%d", i),
			FileSpec: fs,
		})
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })

	c.document.Catalog.Names.EmbeddedFiles = files
}

// Embed a file. Calling this method twice with the same id
// won't embed the content twice.
func (c *Output) EmbedFile(fileID string, a backend.Attachment) {
	ptr := c.embeddedFiles[fileID] // cache the attachment by id
	if ptr != nil {
		return
	}

	c.embeddedFiles[fileID] = newFileSpec(a)
}

func bookmarksToOutline(root []backend.BookmarkNode, pages []*outputPage) *model.Outline {
	var nodeToItem func(node backend.BookmarkNode, parent model.OutlineNode) *model.OutlineItem

	nodesToItem := func(nodes []backend.BookmarkNode, parent model.OutlineNode) *model.OutlineItem {
		var first, lastChild *model.OutlineItem
		for i, node := range nodes {
			item := nodeToItem(node, parent)
			if i == 0 {
				first = item
			}
			if lastChild != nil {
				lastChild.Next = item
			}
			lastChild = item
		}
		return first
	}

	nodeToItem = func(node backend.BookmarkNode, parent model.OutlineNode) *model.OutlineItem {
		out := &model.OutlineItem{
			Parent: parent,
			Title:  node.Label,
			Open:   node.Open,
			Dest: model.DestinationExplicitIntern{
				Page: &pages[node.PageIndex].page,
				Location: model.DestinationLocationXYZ{
					Left: model.ObjFloat(node.X),
					Top:  model.ObjFloat(node.Y),
				},
			},
		}
		out.First = nodesToItem(node.Children, out)
		return out
	}
	var outline model.Outline
	outline.First = nodesToItem(root, &outline)
	return &outline
}

func (c *Output) SetBookmarks(root []backend.BookmarkNode) {
	c.document.Catalog.Outlines = bookmarksToOutline(root, c.pages)
}

// Finalize setup and returns the final document
func (c *Output) Finalize() model.Document {
	pages := make([]model.PageNode, len(c.pages))
	for i, p := range c.pages {
		p.finalize()
		pages[i] = &p.page
	}
	c.document.Catalog.Pages = model.PageTree{
		Kids: pages,
	}

	// fonts
	c.writeFonts()

	return c.document
}

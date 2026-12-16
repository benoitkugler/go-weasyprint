package test

import (
	"github.com/go-text/typesetting/fontscan"

	"github.com/benoitkugler/webrender/text"
)

// LoadTestFontConfig loads the font index in [cacheDir],
// creating it if needed.
func LoadTestFontConfig(cacheDir string) (*text.FontConfigurationGotext, error) {
	fm := fontscan.NewFontMap(nil)
	err := fm.UseSystemFonts(cacheDir)
	if err != nil {
		return nil, err
	}
	return text.NewFontConfigurationGotext(fm), nil
}

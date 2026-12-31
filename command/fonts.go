// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from ListTypeInfo in MagickCore/type.c, and GetMaxTextGlyphs in MagickCore/annotate.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Typesetter returns the typesetter for the texts of the session. It reads only the font files that the security rules permit.
func (s *Session) Typesetter() draw.Typesetter {
	if s.typesetter == nil {
		s.typesetter = &fonts.Typesetter{Read: s.ReadData, Fixed: s.policyValue("font"), Warn: s.Warn}
	}
	return s.typesetter
}

// DrawSettings returns the settings for lines, areas and texts.
//
// Parameters:
//   - p: the image, or nil.
func (s *Session) DrawSettings(p *Picture) draw.Settings {
	d, err := draw.ReadSettings(&s.Settings.Properties)
	s.Warn(err)
	d.FillPattern, d.StrokePattern = s.Settings.Fill, s.Settings.Stroke
	d.Typesetter = s.Typesetter()
	limit, _ := s.Setting(p, maxLetters)
	d.Text.MaxLetters = draw.ParseMaxLetters(s.limitLetters(limit))
	if p != nil {
		hints, _ := p.Properties.Get("type:hinting")
		d.Text.Unhinted = strings.EqualFold(hints, "off")
	}
	return d
}

// maxLetters is the name of the setting with the largest number of letters of a text.
const maxLetters = "text:max-glyphs"

// limitLetters returns the limit for the number of letters of a text. The security rules can have a stricter limit than the user.
//
// Parameters:
//   - limit: the limit of the user, or an empty text.
func (s *Session) limitLetters(limit string) string {
	rule := s.policyValue("max-text-glyphs")
	if rule == "" || strings.EqualFold(rule, "unlimited") && limit != "" {
		return limit
	}
	if limit == "" || strings.EqualFold(limit, "unlimited") || number.ParseSize(limit) > number.ParseSize(rule) {
		return rule
	}
	return limit
}

// expandText is [Session.Expand] for the text of a format such as LABEL. The escapes such as "%w" give the size that the user selected.
//
// Parameters:
//   - name: the name of the format.
//   - text: the text.
func (s *Session) expandText(name, text string) (string, error) {
	if !strings.Contains(text, "%") {
		return s.Expand(nil, text)
	}
	r := geometry.Rect{}
	geometry.Absolute(s.Settings.Text("size"), &r)
	m, err := raster.New(max(r.Width, 1), max(r.Height, 1), raster.LinearGRAY)
	if err != nil {
		return "", err
	}
	m.Space = raster.SRGB
	for _, side := range []struct {
		length int
		escape string
	}{{r.Width, "%w"}, {r.Height, "%h"}} {
		if side.length <= 0 {
			text = strings.NewReplacer("%%", "%%", side.escape, "0").Replace(text)
		}
	}
	p := &Picture{Image: m, Source: text, File: text}
	p.Format = name
	return s.Expand(p, text)
}

// listFonts writes the fonts that have a name.
func listFonts(w io.Writer) {
	list := slices.DeleteFunc(slices.Collect(fonts.Default().All()), func(f *fonts.Font) bool { return f.Hidden })
	slices.SortStableFunc(list, func(a, b *fonts.Font) int {
		return strings.Compare(strings.ToLower(a.Source), strings.ToLower(b.Source))
	})
	source := ""
	for _, f := range list {
		if !strings.EqualFold(f.Source, source) {
			fmt.Fprintf(w, "\nPath: %s\n", f.Source)
		}
		source = f.Source
		fmt.Fprintf(w, "  Font: %s\n", f.Name)
		for _, line := range [][3]string{
			{"family", f.Family, "not defined"}, {"style", properName("style", f.Style), "Undefined"},
			{"stretch", properName("stretch", f.Stretch), "Undefined"}, {"weight", fmt.Sprint(f.Weight), ""},
			{"metrics", f.Metrics, "not defined"}, {"glyphs", f.Glyphs, "not defined"}, {"index", fmt.Sprint(f.Index), ""},
		} {
			if line[1] == "" {
				line[1] = line[2]
			}
			fmt.Fprintf(w, "    %s: %s\n", line[0], line[1])
		}
	}
}

// properName returns a name with its capital letters, such as "Italic".
//
// Parameters:
//   - list: the list of the names. Refer to [MatchName].
//   - name: the name in lowercase letters.
func properName(list, name string) string {
	proper, _ := MatchName(list, name)
	return proper
}

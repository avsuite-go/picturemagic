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

// Changed: ported to Go from GetMagickProperty in MagickCore/property.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/profile"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// Version is the text of the option -version.
const Version = "PictureMagic (follows ImageMagick 7.1.2-39 Q16-HDRI)"

// property is the function for one percent escape.
type property func(s *Session, p *Picture) string

// letters has the escapes with one letter, such as "%w".
var letters = map[byte]property{
	'b': func(_ *Session, p *Picture) string { return formatSize(p.Bytes, false, "B", 6) },
	'c': func(_ *Session, p *Picture) string { return p.text("comment") },
	'd': func(_ *Session, p *Picture) string { return directory(p) },
	'e': func(_ *Session, p *Picture) string { return extension(splitName(p.Source).path) },
	'f': func(_ *Session, p *Picture) string { return baseName(p) },
	'g': func(_ *Session, p *Picture) string { return pageText(p) },
	'h': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Height()) },
	'i': func(_ *Session, p *Picture) string { return p.File },
	'k': func(_ *Session, p *Picture) string { return strconv.Itoa(statistics.Colors(p.Image)) },
	'l': func(_ *Session, p *Picture) string { return p.text("label") },
	'm': func(_ *Session, p *Picture) string { return p.Format },
	'n': func(s *Session, _ *Picture) string { return strconv.Itoa(max(len(s.Images), 1)) },
	'o': func(s *Session, _ *Picture) string { return s.Settings.Text("filename") },
	'p': func(s *Session, p *Picture) string { return strconv.Itoa(max(slices.Index(s.Images, p), 0)) },
	'q': func(*Session, *Picture) string { return "16" },
	'r': func(_ *Session, p *Picture) string {
		return class(p) + " " + p.Space.String() + " " + alphaWord(p, "Alpha")
	},
	's': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Scene) },
	't': func(_ *Session, p *Picture) string { return rootName(p) },
	'u': func(*Session, *Picture) string { return "" },
	'w': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Width()) },
	'x': func(_ *Session, p *Picture) string { return resolution(p, p.Resolution.X) },
	'y': func(_ *Session, p *Picture) string { return resolution(p, p.Resolution.Y) },
	'z': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Depth) },
	'A': func(_ *Session, p *Picture) string {
		if p.Has(raster.Alpha) {
			return p.AlphaMode.String()
		}
		return "Undefined"
	},
	'B': func(_ *Session, p *Picture) string { return strconv.FormatInt(p.Bytes, 10) },
	'C': func(_ *Session, p *Picture) string { return p.Compression.String() },
	'D': func(_ *Session, p *Picture) string { return p.Animation.Dispose.String() },
	'G': func(_ *Session, p *Picture) string { return fmt.Sprintf("%dx%d", p.BaseWidth, p.BaseHeight) },
	'H': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Page.Height) },
	'M': func(_ *Session, p *Picture) string { return p.Source },
	'N': func(s *Session, p *Picture) string {
		if n := len(s.Images); n > 0 && s.Images[n-1] == p {
			return strconv.Itoa(n) + "\n"
		}
		return ""
	},
	'O': func(_ *Session, p *Picture) string { return fmt.Sprintf("%+d%+d", p.Page.X, p.Page.Y) },
	'P': func(_ *Session, p *Picture) string { return fmt.Sprintf("%dx%d", p.Page.Width, p.Page.Height) },
	'Q': func(_ *Session, p *Picture) string {
		if p.Quality == 0 {
			return "92"
		}
		return strconv.Itoa(p.Quality)
	},
	'S': func(*Session, *Picture) string { return strconv.Itoa(math.MaxInt32) },
	'T': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Animation.Delay) },
	'U': func(_ *Session, p *Picture) string { return p.Resolution.Unit.String() },
	'W': func(_ *Session, p *Picture) string { return strconv.Itoa(p.Page.Width) },
	'X': func(_ *Session, p *Picture) string { return fmt.Sprintf("%+d", p.Page.X) },
	'Y': func(_ *Session, p *Picture) string { return fmt.Sprintf("%+d", p.Page.Y) },
	'#': func(_ *Session, p *Picture) string { return statistics.Signature(p.Image, p.Selection) },
	'@': func(_ *Session, p *Picture) string {
		r := bounds(p)
		return fmt.Sprintf("%dx%d%+d%+d", r.Width, r.Height, r.X, r.Y)
	},
}

// properties has the escapes with a name, such as "%[colorspace]".
var properties = map[string]property{
	"basename":  letters['t'],
	"bit-depth": func(_ *Session, p *Picture) string { return strconv.Itoa(statistics.Depth(p.Image, p.Selection)) },
	"bounding-box": func(_ *Session, p *Picture) string {
		r := bounds(p)
		return fmt.Sprintf("%d,%d %d,%d", r.X, r.Y, r.X+r.Width, r.Y+r.Height)
	},
	"channels": func(_ *Session, p *Picture) string {
		alpha := " "
		if p.Has(raster.Alpha) {
			alpha = "a"
		}
		count := len(p.Channels())
		for _, mask := range [][]float32{p.ReadMask, p.WriteMask} {
			if mask != nil {
				count++
			}
		}
		return strings.ToLower(fmt.Sprintf("%v%s %d.0", p.Space, alpha, count))
	},
	"colors":     letters['k'],
	"colorspace": func(_ *Session, p *Picture) string { return p.Space.String() },
	"compose": func(_ *Session, p *Picture) string {
		if name, known := MatchName("compose", attribute(p, "compose")); known && name != "Undefined" {
			return name
		}
		return "Over"
	},
	"convex-hull":                func(s *Session, p *Picture) string { return pointTexts(hullOf(s, p)) },
	"convex-hull:extreme-points": func(s *Session, p *Picture) string { return pointTexts(extremePoints(hullOf(s, p))) },
	"compression":                letters['C'], "depth": letters['z'], "directory": letters['d'], "extension": letters['e'],
	"gamma":  func(s *Session, p *Picture) string { return number.Format(p.Gamma, s.Precision()) },
	"height": func(_ *Session, p *Picture) string { return strconv.Itoa(p.BaseHeight) },
	"input":  letters['i'], "interlace": func(_ *Session, p *Picture) string {
		return max(p.Interlace, raster.InterlaceNone).String()
	}, "magick": letters['m'],
	"mime:type": func(_ *Session, p *Picture) string {
		if f := format.Find(p.Format); f != nil {
			return f.MIME
		}
		return ""
	},
	"opaque": func(_ *Session, p *Picture) string {
		if p.IsOpaque() {
			return "True"
		}
		return "False"
	},
	"orientation": func(_ *Session, p *Picture) string { return p.Orientation.String() },
	"output":      letters['o'], "page": letters['P'],
	"printsize.x": func(s *Session, p *Picture) string {
		return number.Format(reciprocal(p.Resolution.X)*float64(p.Width()), s.Precision())
	},
	"printsize.y": func(s *Session, p *Picture) string {
		return number.Format(reciprocal(p.Resolution.Y)*float64(p.Height()), s.Precision())
	},
	"profile:icc": func(_ *Session, p *Picture) string {
		texts := profile.Texts(&p.Metadata)
		text, _ := texts.Get("icc:description")
		return text
	},
	"profiles": func(_ *Session, p *Picture) string {
		var names []string
		for name := range p.Profiles.All {
			names = append(names, name)
		}
		slices.Sort(names)
		return strings.Join(names, ",")
	},
	"quality":      func(_ *Session, p *Picture) string { return strconv.Itoa(p.Quality) },
	"resolution.x": func(_ *Session, p *Picture) string { return number.Format(p.Resolution.X, 6) },
	"resolution.y": func(_ *Session, p *Picture) string { return number.Format(p.Resolution.Y, 6) },
	"scene":        letters['s'], "scenes": letters['n'], "size": letters['b'],
	"type": func(_ *Session, p *Picture) string { return statistics.Type(p.Image).String() }, "units": letters['U'],
	"entropy":            measured(func(v statistics.Values) float64 { return v.Entropy }),
	"kurtosis":           measured(func(v statistics.Values) float64 { return v.Kurtosis }),
	"mean":               measured(func(v statistics.Values) float64 { return v.Mean }),
	"median":             measured(func(v statistics.Values) float64 { return v.Median }),
	"skewness":           measured(func(v statistics.Values) float64 { return v.Skewness }),
	"standard-deviation": measured(func(v statistics.Values) float64 { return v.Deviation }),
	"max":                highest, "maxima": highest, "min": lowest, "minima": lowest,
	"version": func(*Session, *Picture) string { return Version },
	"width":   func(_ *Session, p *Picture) string { return strconv.Itoa(p.BaseWidth) },
}

// measured makes the function for an escape that gives one of the statistics.
//
// Parameters:
//   - part: selects the value.
func measured(part func(statistics.Values) float64) property {
	return func(s *Session, p *Picture) string {
		return number.Format(part(statistics.Of(p.Image, p.Selection).Overall), s.Precision())
	}
}

// lowest returns the lowest sample of an image.
func lowest(s *Session, p *Picture) string {
	low, _ := statistics.Range(p.Image, p.Selection)
	return number.Format(low, s.Precision())
}

// highest returns the highest sample of an image.
func highest(s *Session, p *Picture) string {
	_, high := statistics.Range(p.Image, p.Selection)
	return number.Format(high, s.Precision())
}

// letter returns the value for an escape such as "%w". The second result tells if there is a value.
//
// Parameters:
//   - p: the image, or nil.
//   - c: the letter.
func (s *Session) letter(p *Picture, c byte) (string, bool) {
	get := letters[c]
	switch {
	case p == nil && c == 'n':
		return "0", true
	case p == nil && c == 'N':
		return "", true
	case get == nil || p == nil && c != 'o' && c != 'u' && c != 'S':
		return "", false
	}
	return get(s, p), true
}

// property returns the value for an escape such as "%[colorspace]". The second result tells if there is a value.
//
// Parameters:
//   - p: the image, or nil.
//   - name: the name.
func (s *Session) property(p *Picture, name string) (string, bool) {
	if len(name) == 1 {
		return s.letter(p, name[0])
	}
	if paper, found := cutPrefix(name, "papersize:"); found {
		var r geometry.Rect
		geometry.Absolute(geometry.Paper(paper), &r)
		return fmt.Sprintf("%dx%d", r.Width, r.Height), true
	}
	if _, found := cutPrefix(name, "minimum-bounding-box"); found && p != nil {
		if v, found := p.Properties.Get(name); found && strings.Contains(name, ":") {
			return v, true // A calculation before this one stored the value.
		}
		v := smallestBox(s, p)
		return v, v != ""
	}
	get := properties[strings.ToLower(name)]
	if get == nil || p == nil && !strings.EqualFold(name, "version") {
		return "", false
	}
	return get(s, p), true
}

// text returns a property of the image, or an empty text.
func (p *Picture) text(name string) string {
	v, _ := p.Properties.Get(name)
	return v
}

// attribute returns a setting that belongs to an image, or an empty text.
func attribute(p *Picture, name string) string {
	v, _ := p.Attributes.Get(name)
	return v
}

// directory returns the directory of the file of an image, without a separator at the end.
func directory(p *Picture) string {
	d, _ := filepath.Split(splitName(p.Source).path)
	return strings.TrimSuffix(d, string(filepath.Separator))
}

// baseName returns the name of the file without its directory.
func baseName(p *Picture) string {
	_, name := filepath.Split(splitName(p.Source).path)
	return name
}

// rootName returns the name of the file without its directory and without its extension.
func rootName(p *Picture) string {
	name := baseName(p)
	if e := extension(name); e != "" {
		name = strings.TrimSuffix(name, "."+e)
	}
	return name
}

// class returns the storage of the samples: the colors themselves, or numbers of a palette.
func class(p *Picture) string {
	if len(p.Palette) > 0 {
		return "PseudoClass"
	}
	return "DirectClass"
}

// alphaWord returns a word if the image has an alpha channel.
func alphaWord(p *Picture, word string) string {
	if p.Has(raster.Alpha) {
		return word
	}
	return ""
}

// resolution returns the number of pixels in a unit of length, or the usual value 72 dots per inch.
func resolution(p *Picture, value float64) string {
	if math.Abs(value) <= 1e-12 {
		value = 72
		if p.Resolution.Unit == raster.PixelsPerCentimeter {
			value /= 2.54
		}
	}
	return number.Format(value, 17)
}

// reciprocal returns 1/v. It does not give an infinite result.
func reciprocal(v float64) float64 {
	if math.Abs(v) < 1e-12 {
		return math.Copysign(1e12, v)
	}
	return 1 / v
}

// bounds returns the area of an image without its edges. If all pixels have the same color, the size is 0.
func bounds(p *Picture) geometry.Rect {
	r, err := transform.BoundingBox(p.Image, transform.TrimOptions{Fuzz: ParseFuzz(attribute(p, "fuzz"))})
	if err != nil {
		return geometry.Rect{}
	}
	return r
}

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

// Changed: ported to Go from MagickCore/identify.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"io"
	"iter"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// maxHistogram is the largest number of colors that the information of an image shows.
const maxHistogram = 1024

// report writes the full information of one image.
type report struct {
	strings.Builder
	*Session
	*Picture
	scenes int // The number of images in the list.
}

// inform writes all information about an image: its settings, statistics, colors and properties.
//
// Parameters:
//   - w: the destination.
//   - p: the image.
//   - scenes: the number of images in the list.
func (s *Session) inform(w io.Writer, p *Picture, scenes int) error {
	r := &report{Session: s, Picture: p, scenes: scenes}
	r.file()
	if err := r.samples(); err != nil {
		return err
	}
	r.palette()
	r.settings()
	r.tables()
	r.costs()
	_, err := io.WriteString(w, r.String())
	return err
}

// line writes a name and a value.
//
// Parameters:
//   - level: the number of names above this one. It selects the space at the start of the line.
//   - name: the name.
//   - pattern: the pattern for fmt. If it is empty, there is no value.
//   - values: the values for the pattern.
func (r *report) line(level int, name, pattern string, values ...any) {
	r.WriteString(strings.Repeat("  ", level) + name + ":")
	if pattern != "" {
		r.WriteByte(' ')
		fmt.Fprintf(&r.Builder, pattern, values...)
	}
	r.WriteByte('\n')
}

// value returns the value of a percent escape, such as "colorspace".
func (r *report) value(name string) string { return properties[name](r.Session, r.Picture) }

// short returns a number with 6 digits.
func short(v float64) string { return number.Format(v, 6) }

// long returns a number with the digits that the user selected.
func (r *report) long(v float64) string { return number.Format(v, r.Precision()) }

// file writes the information about the file and the size of the image.
func (r *report) file() {
	r.WriteString("Image:\n")
	r.line(1, "Filename", "%s", r.File)
	if r.Source != "" && r.Source != r.File {
		r.line(1, "Base filename", "%s", baseName(r.Picture))
	}
	if r.Mode != 0 {
		r.line(1, "Permissions", "%s", r.Mode.Perm().String()[1:])
	}
	if f := format.Find(r.Format); f == nil {
		r.line(1, "Format", "%s", r.Format)
	} else {
		r.line(1, "Format", "%s (%s)", r.Format, f.Description)
		if f.MIME != "" {
			r.line(1, "Mime type", "%s", f.MIME)
		}
	}
	r.line(1, "Class", "%s", class(r.Picture))
	start := geometry.Rect{}
	geometry.Absolute(attribute(r.Picture, "tile-offset"), &start)
	r.line(1, "Geometry", "%dx%d%+d%+d", r.Width(), r.Height(), start.X, start.Y)
	if r.BaseWidth != 0 && (r.BaseWidth != r.Width() || r.BaseHeight != r.Height()) {
		r.line(1, "Base geometry", "%dx%d", r.BaseWidth, r.BaseHeight)
	}
	if x, y := r.Resolution.X, r.Resolution.Y; x != 0 && y != 0 {
		r.line(1, "Resolution", "%sx%s", short(x), short(y))
		r.line(1, "Print size", "%sx%s", short(float64(r.Width())/x), short(float64(r.Height())/y))
	}
	r.line(1, "Units", "%v", r.Resolution.Unit)
}

// samples writes the types of the samples and their statistics.
func (r *report) samples() error {
	r.line(1, "Colorspace", "%v", r.Space)
	kind := statistics.Type(r.Image)
	r.line(1, "Type", "%v", kind)
	if r.Type != kind {
		r.line(1, "Base type", "%v", r.Type)
	}
	endian := "Undefined"
	if r.LittleEndian {
		endian = "LSB"
	}
	r.line(1, "Endianness", "%s", endian)
	if depth := statistics.Depth(r.Image, r.Selection); depth != r.Depth {
		r.line(1, "Depth", "%d/%d-bit", r.Depth, depth)
	} else {
		r.line(1, "Depth", "%d-bit", depth)
	}
	r.line(1, "Channels", "%d.0", len(r.Channels()))
	s := statistics.Of(r.Image, r.Selection)
	channels := r.named(s.Channels)
	r.line(1, "Channel depth", "")
	for _, c := range channels {
		r.line(2, c.name, "%d-bit", c.Depth)
	}
	r.line(1, "Channel statistics", "")
	r.line(2, "Pixels", "%d", r.Width()*r.Height())
	for _, c := range channels {
		r.values(c.name, c.Values)
	}
	if !r.Space.IsGray() {
		r.line(1, "Image statistics", "")
		r.values("Overall", s.Overall)
	}
	if err := r.shapes(channels); err != nil {
		return err
	}
	if r.Space == raster.CMYK {
		r.line(1, "Total ink density", "%s%%", r.long(100*statistics.Ink(r.Image)/raster.Max))
	}
	return nil
}

// namedValues has the statistics of a channel and its name.
type namedValues struct {
	name string
	statistics.Channel
}

// named gives names to the channels. As in ImageMagick, a color space without special names shows alpha two times.
func (r *report) named(channels []statistics.Channel) []namedValues {
	names := []string{"Red", "Green", "Blue", "Black"}
	switch {
	case r.Space.IsGray():
		names = []string{"Gray"}
	case r.Space == raster.CMYK:
		names = []string{"Cyan", "Magenta", "Yellow", "Black"}
	case r.Space != raster.SRGB && r.Space != raster.RGB:
		names = nil
	}
	var result []namedValues
	for _, c := range channels {
		if names == nil {
			result = append(result, namedValues{fmt.Sprint("Channel ", r.Offset(c.Channel)), c})
		}
		if c.Channel == raster.Alpha {
			result = append(result, namedValues{"Alpha", c})
		} else if names != nil {
			result = append(result, namedValues{names[c.Channel], c})
		}
	}
	return result
}

// values writes the statistics of one channel. The first number of a line agrees with the depth of the image. The number in
// parentheses is relative to full intensity.
func (r *report) values(name string, v statistics.Values) {
	scale := 1.0
	if r.Depth > 0 && r.Depth <= 16 {
		scale = 1 / float64(float32(raster.Max)/float32(raster.DepthMax(r.Depth)))
	}
	pair := func(name, space string, v, scaled float64) {
		r.line(3, name, "%s%s(%s)", r.long(scaled), space, r.long(v/raster.Max))
	}
	r.line(2, name, "")
	pair("min", "  ", v.Min, float64(float32(scale*v.Min)))
	pair("max", " ", v.Max, float64(float32(scale*v.Max)))
	pair("mean", " ", v.Mean, scale*v.Mean)
	pair("median", " ", v.Median, scale*v.Median)
	pair("standard deviation", " ", v.Deviation, scale*v.Deviation)
	r.line(3, "kurtosis", "%s", r.long(v.Kurtosis))
	r.line(3, "skewness", "%s", r.long(v.Skewness))
	r.line(3, "entropy", "%s", r.long(v.Entropy))
}

// palette writes the first transparent color, the colors of a simple image, and the palette.
func (r *report) palette() {
	spec := func(c raster.Color) colors.Spec {
		return colors.Spec{Color: c, Space: r.Space, Depth: r.Depth, HasAlpha: r.Has(raster.Alpha)}
	}
	if alpha := r.Offset(raster.Alpha); alpha >= 0 {
		step := len(r.Channels())
		for i := alpha; i < len(r.Pix); i += step {
			if r.Pix[i] == 0 {
				c := colors.At(r.Image, i/step%r.Width(), i/step/r.Width())
				r.line(1, "Alpha", "%s   %s", c.Name(r.Precision()), c.Hex())
				break
			}
		}
	}
	entries, few := statistics.Histogram(r.Image, maxHistogram)
	if r.Has(raster.Index) {
		few = len(r.Palette) <= maxHistogram
	}
	if few {
		r.line(1, "Colors", "%d", len(entries))
		r.line(1, "Histogram", "")
		for _, e := range entries {
			c := spec(e.Color)
			fmt.Fprintf(&r.Builder, "    %10d: %s %s %s\n", e.Count, c.Tuple(false, r.Precision()), c.Hex(), c.Name(r.Precision()))
		}
	} else if v, _ := r.Setting(r.Picture, "identify:unique-colors"); isTrue(v) {
		r.line(1, "Colors", "%d", statistics.Colors(r.Image))
	}
	if !r.Has(raster.Index) {
		return
	}
	r.line(1, "Colormap entries", "%d", len(r.Palette))
	r.line(1, "Colormap", "")
	if len(r.Palette) <= maxHistogram {
		for i, color := range r.Palette {
			c := spec(color)
			c.HasAlpha = true
			r.line(2, fmt.Sprint(i), "%s %s %s", c.Tuple(true, r.Precision()), c.Hex(), c.Name(r.Precision()))
		}
	}
}

// settings writes the values that belong to the image.
func (r *report) settings() {
	r.line(1, "Rendering intent", "%v", r.Intent)
	if r.Gamma != 0 {
		r.line(1, "Gamma", "%s", short(r.Gamma))
	}
	linear := r.Space == raster.RGB || r.Space == raster.XYZ || r.Space == raster.XyY
	if c := r.Chromaticities; c != nil || !r.Space.IsGray() && !linear {
		if c == nil {
			c = &raster.SRGBPrimaries
		}
		r.line(1, "Chromaticity", "")
		for _, part := range []struct {
			name string
			raster.Point
		}{{"red primary", c.Red}, {"green primary", c.Green}, {"blue primary", c.Blue}, {"white point", c.White}} {
			r.line(2, part.name, "(%s,%s,%s)", short(part.X), short(part.Y), short(1-(part.X+part.Y)))
		}
	}
	if r.Tile.Width*r.Tile.Height != 0 {
		r.line(1, "Tile geometry", "%dx%d%+d%+d", r.Tile.Width, r.Tile.Height, r.Tile.X, r.Tile.Y)
	}
	named := func(c raster.Color) string {
		return colors.Spec{Color: c, Depth: 16, HasAlpha: c.Alpha != raster.Max}.Name(r.Precision())
	}
	setting := func(name, usual string) string {
		if c, err := colors.Parse(attribute(r.Picture, name)); err == nil && attribute(r.Picture, name) != "" {
			return c.Name(r.Precision())
		}
		return usual
	}
	r.line(1, "Matte color", "%s", setting("mattecolor", "grey74"))
	r.line(1, "Background color", "%s", named(r.Background))
	r.line(1, "Border color", "%s", setting("bordercolor", "srgb(223,223,223)"))
	transparent := "black"
	if r.Transparent != nil {
		transparent = named(*r.Transparent)
	}
	r.line(1, "Transparent color", "%s", transparent)
	r.line(1, "Interlace", "%s", r.value("interlace"))
	r.line(1, "Intensity", "%s", r.Intensity)
	r.line(1, "Compose", "%s", r.value("compose"))
	if r.Page != (raster.Page{}) {
		r.line(1, "Page geometry", "%s", pageText(r.Picture))
	}
	if r.Page.X != 0 || r.Page.Y != 0 {
		r.line(1, "Origin geometry", "%+d%+d", r.Page.X, r.Page.Y)
	}
	a := r.Animation
	r.line(1, "Dispose", "%v", a.Dispose)
	if a.Delay != 0 {
		r.line(1, "Delay", "%dx%d", a.Delay, a.Ticks)
	}
	if a.Iterations != 1 {
		r.line(1, "Iterations", "%d", a.Iterations)
	}
	if r.scenes > 1 {
		r.line(1, "Scene", "%d of %d", r.Scene, r.scenes)
	} else if r.Scene != 0 {
		r.line(1, "Scene", "%d", r.Scene)
	}
	r.line(1, "Compression", "%v", r.Compression)
	if r.Quality != 0 {
		r.line(1, "Quality", "%d", r.Quality)
	}
	r.line(1, "Orientation", "%v", r.Orientation)
}

// tables writes the profiles, the properties and the other values with names.
func (r *report) tables() {
	if r.Profiles.Len() > 0 {
		r.line(1, "Profiles", "")
		for name, data := range sorted(&r.Profiles) {
			r.line(2, "Profile-"+name, "%d bytes", len(data))
			if strings.EqualFold(name, "iptc") {
				r.captions(data)
			}
		}
	}
	list := func(title string, table raster.Properties) {
		if table.Len() == 0 {
			return
		}
		r.line(1, title, "")
		for name, value := range sorted(&table) {
			r.line(2, name, "%s", value)
		}
	}
	properties := r.Properties.Clone()
	properties.Set("signature", statistics.Signature(r.Image, r.Selection))
	list("Properties", properties)
	list("Artifacts", r.Artifacts)
	list("Registry", r.registry)
}

// sorted returns the values of a table in the order of their names. The order ignores the case of the letters.
func sorted[V any](table *raster.Table[V]) iter.Seq2[string, V] {
	values := maps.Collect(table.All)
	names := slices.SortedFunc(maps.Keys(values), func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return func(yield func(string, V) bool) {
		for _, name := range names {
			if !yield(name, values[name]) {
				return
			}
		}
	}
}

// captionNames has the names of the most important records in an IPTC profile.
var captionNames = map[byte]string{5: "Image Name", 7: "Edit Status", 10: "Priority", 15: "Category", 20: "Supplemental Category",
	22: "Fixture Identifier", 25: "Keyword", 30: "Release Date", 35: "Release Time", 40: "Special Instructions",
	45: "Reference Service", 47: "Reference Date", 50: "Reference Number", 55: "Created Date", 60: "Created Time",
	65: "Originating Program", 70: "Program Version", 75: "Object Cycle", 80: "Byline", 85: "Byline Title", 90: "City",
	92: "Sub-Location", 95: "Province State", 100: "Country Code", 101: "Country", 103: "Original Transmission Reference",
	105: "Headline", 110: "Credit", 115: "Src", 116: "Copyright String", 120: "Caption", 121: "Local Caption", 122: "Caption Writer"}

// captions writes the texts of an IPTC profile.
func (r *report) captions(data []byte) {
	for i := 0; i+5 < len(data); {
		if data[i] != 0x1c {
			i++
			continue
		}
		set, record := data[i+1], data[i+2]
		name := captionNames[record]
		switch {
		case record >= 200 && record <= 219:
			name = fmt.Sprint("Custom Field ", record-199)
		case name == "":
			name = "unknown"
		}
		length := int(data[i+3])<<8 | int(data[i+4])
		i += 5
		length = min(length, len(data)-i)
		r.line(3, fmt.Sprintf("%s[%d,%d]", name, set, record), "%s", data[i:i+length])
		i += length
	}
}

// costs writes the size of the image and the time that the program used.
func (r *report) costs() {
	tainted := "False"
	if r.Tainted {
		tainted = "True"
	}
	r.line(1, "Tainted", "%s", tainted)
	r.line(1, "Filesize", "%s", formatSize(r.Bytes, true, "B", 6))
	pixels := int64(r.Width()) * int64(r.Height())
	r.line(1, "Number pixels", "%s", formatSize(pixels, false, "", 6))
	r.line(1, "Pixel cache type", "Memory")
	d := time.Since(r.start)
	r.line(1, "Pixels per second", "%s", formatSize(int64(min(float64(pixels)/d.Seconds(), math.MaxInt64/2)), false, "P", 6))
	r.line(1, "User time", "%.3fu", d.Seconds())
	r.line(1, "Elapsed time", "%s", clock(d))
	r.line(1, "Version", "%s", Version)
}

// clock returns a time with minutes and seconds, such as "0:01.250".
func clock(d time.Duration) string {
	return fmt.Sprintf("%d:%02d.%03d", int(d.Minutes()), int(d.Seconds())%60, d.Milliseconds()%1000)
}

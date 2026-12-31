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
	"cmp"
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
	"github.com/avsuite-go/picturemagic/internal/notation"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// report writes the full information of one image.
type report struct {
	strings.Builder
	facts
}

// inform writes all information about an image: its settings, statistics, colors and properties.
//
// Parameters:
//   - w: the destination.
//   - p: the image.
//   - scenes: the number of images in the list.
func (s *Session) inform(w io.Writer, p *Picture, scenes int) error {
	r := &report{facts: facts{s, p, scenes}}
	r.file()
	r.samples()
	r.moments()
	r.features()
	r.ink()
	r.palette()
	r.settings()
	r.outline()
	r.profiles()
	r.tables()
	r.others()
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
	position := r.position()
	r.line(1, "Geometry", "%dx%d%+d%+d", r.Width(), r.Height(), position.X, position.Y)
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
func (r *report) samples() {
	r.line(1, "Colorspace", "%v", r.Space)
	kind := statistics.Type(r.Image)
	r.line(1, "Type", "%v", kind)
	if r.Type != kind {
		r.line(1, "Base type", "%v", r.Type)
	}
	r.line(1, "Endianness", "%s", r.endian())
	if depth := statistics.Depth(r.Image, r.Selection); depth != r.Depth {
		r.line(1, "Depth", "%d/%d-bit", r.Depth, depth)
	} else {
		r.line(1, "Depth", "%d-bit", depth)
	}
	r.line(1, "Channels", "%d.0", len(r.Channels()))
	s := statistics.Of(r.Image, r.Selection)
	values := map[raster.Channel]statistics.Values{}
	for _, c := range s.Channels {
		values[c.Channel] = c.Values
	}
	channels := r.labels("Channel %d")
	r.line(1, "Channel depth", "")
	for _, c := range channels {
		r.line(2, c.name, "%d-bit", values[c.channel].Depth)
	}
	r.line(1, "Channel statistics", "")
	r.line(2, "Pixels", "%d", r.Width()*r.Height())
	for _, c := range channels {
		r.values(c.name, values[c.channel])
	}
	if !r.Space.IsGray() {
		r.line(1, "Image statistics", "")
		r.values("Overall", s.Overall)
	}
}

// ink writes the quantity of ink for an image with the colors of a printer.
func (r *report) ink() {
	if r.Space == raster.CMYK {
		r.line(1, "Total ink density", "%s", r.inkText())
	}
}

// label is a channel with its name.
type label struct {
	name    string
	channel raster.Channel
}

// labels gives names to the selected channels. As in ImageMagick, a color space without special names shows alpha two times.
//
// Parameters:
//   - other: the name for the channels of these color spaces. It can have a "%d" for the position of the channel.
func (r *report) labels(other string) []label {
	names := []string{"Red", "Green", "Blue", "Black"}
	switch {
	case r.Space.IsGray():
		names = []string{"Gray"}
	case r.Space == raster.CMYK:
		names = []string{"Cyan", "Magenta", "Yellow", "Black"}
	case r.Space != raster.SRGB && r.Space != raster.RGB:
		names = nil
	}
	var result []label
	for i, c := range r.Channels() {
		if c == raster.Index || !r.Selection.Has(c) {
			continue
		}
		if names == nil {
			result = append(result, label{strings.Replace(other, "%d", fmt.Sprint(i), 1), c})
		}
		if c == raster.Alpha {
			result = append(result, label{"Alpha", c})
		} else if names != nil {
			result = append(result, label{names[c], c})
		}
	}
	return result
}

// values writes the statistics of one channel. The first number of a line agrees with the depth of the image. The number in
// parentheses is relative to full intensity.
func (r *report) values(name string, v statistics.Values) {
	scale := r.scale()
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
	if c, found := r.clear(); found {
		r.line(1, "Alpha", "%s   %s", c.Name(r.Precision()), c.Hex())
	}
	entries, few := statistics.Histogram(r.Image, statistics.ListLimit)
	if r.Has(raster.Index) {
		few = len(r.Palette) <= statistics.ListLimit
	}
	if few {
		r.line(1, "Colors", "%d", len(entries))
		r.line(1, "Histogram", "")
		r.WriteString(statistics.List(r.Image, entries, r.Precision()))
	} else if v, _ := r.Setting(r.Picture, "identify:unique-colors"); isTrue(v) {
		r.line(1, "Colors", "%d", statistics.Colors(r.Image))
	}
	if !r.Has(raster.Index) {
		return
	}
	r.line(1, "Colormap entries", "%d", len(r.Palette))
	r.line(1, "Colormap", "")
	if len(r.Palette) <= statistics.ListLimit {
		for i, color := range r.Palette {
			c := colors.Spec{Color: color, Space: r.Space, Depth: r.Depth, HasAlpha: true}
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
	if c := r.Primaries(); c != (raster.Primaries{}) {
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
	for _, c := range r.colors() {
		r.line(1, c.name+" color", "%s", c.Name(r.Precision()))
	}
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
	if r.Montage != nil {
		r.line(1, "Montage", "%s", r.Montage.Geometry)
		r.line(1, "Directory", "")
		for _, name := range r.Montage.Names {
			r.WriteString("    " + name + "\n") // Without the information about the files, which can be other files on this computer.
		}
	}
}

// table writes a list of texts with names.
//
// Parameters:
//   - title: the name of the list.
//   - table: the texts.
func (r *report) table(title string, table raster.Properties) {
	if table.Len() == 0 {
		return
	}
	r.line(1, title, "")
	for name, value := range sorted(&table) {
		r.line(2, name, "%s", value)
	}
}

// tables writes the properties of the image. As in ImageMagick, the clipping path is one of them.
func (r *report) tables() {
	properties := r.properties()
	if path, found := r.clippingPath(); found {
		properties.Set(metadata.ClippingPath+firstPath, path)
	}
	r.table("Properties", properties)
}

// others writes the texts that are not a part of the image.
func (r *report) others() {
	r.table("Artifacts", r.Artifacts)
	r.table("Registry", r.registry)
}

// profiles writes the names and the sizes of the profiles.
func (r *report) profiles() {
	if r.Profiles.Len() == 0 {
		return
	}
	r.line(1, "Profiles", "")
	for name, data := range sorted(&r.Profiles) {
		r.line(2, "Profile-"+name, "%d bytes", len(data))
		if strings.EqualFold(name, "iptc") {
			r.captions(data)
		}
	}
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

// captionName returns the name of a record in an IPTC profile. It is empty if the record has no name.
func captionName(record byte) string {
	if record >= 200 && record <= 219 {
		return fmt.Sprint("Custom Field ", record-199)
	}
	return captionNames[record]
}

// captions writes the texts of an IPTC profile.
func (r *report) captions(data []byte) {
	for i := 0; i+5 < len(data); {
		if data[i] != 0x1c {
			i++
			continue
		}
		set, record := data[i+1], data[i+2]
		name := cmp.Or(captionName(record), "unknown")
		length := int(data[i+3])<<8 | int(data[i+4])
		i += 5
		length = min(length, len(data)-i)
		text, _, _ := strings.Cut(string(data[i:i+length]), "\x00")
		fmt.Fprintf(r, "      %s[%d,%d]: ", name, set, record)
		for _, line := range notation.Lines(text) {
			fmt.Fprintln(r, line)
		}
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

// moments writes the shape of the light in the channels, and the perceptual hash, if the user selected this.
func (r *report) moments() {
	if _, found := r.identifyOption("moments"); !found {
		return
	}
	scale := math.Pow(2, float64(r.Depth)) - 1
	write := func(name string, s statistics.Ellipse) {
		r.line(2, name, "")
		r.line(3, "Centroid", "%s,%s", r.long(s.Center.X), r.long(s.Center.Y))
		r.line(3, "Ellipse Semi-Major/Minor axis", "%s,%s", r.long(s.Axes.X), r.long(s.Axes.Y))
		r.line(3, "Ellipse angle", "%s", r.long(s.Angle))
		r.line(3, "Ellipse eccentricity", "%s", r.long(s.Eccentricity))
		r.line(3, "Ellipse intensity", "%s (%s)", r.long(scale*s.Intensity), r.long(s.Intensity))
		// The invariants change with a power of the scale.
		for i, power := range [...]float64{1, 2, 3, 3, 6, 4, 6, 4} {
			r.line(3, fmt.Sprint("I", i+1), "%s (%s)", r.long(s.Invariants[i]/math.Pow(scale, power)), r.long(s.Invariants[i]))
		}
	}
	shape, all := r.shapes()
	r.line(1, "Channel Hu moments", "")
	for _, c := range r.labels("Channel %d") {
		write(c.name, shape(c.channel))
	}
	if !r.Space.IsGray() {
		r.line(1, "Image moments", "")
		write("Overall", all)
	}
	spaces, hash, err := r.hash()
	if err != nil {
		return // The information does not have the hash if there is not sufficient memory for it.
	}
	r.line(1, "Channel perceptual hash", "%s", strings.Join(spaces, ", "))
	for _, c := range r.Channels() {
		if c == raster.Index {
			continue
		}
		r.line(2, fmt.Sprint("Channel ", int(c)), "")
		for i, numbers := range hash(c) {
			r.line(3, fmt.Sprint("PH", i+1), "%s", strings.Join(numbers, ", "))
		}
	}
}

// features writes the texture of the channels, if the user selected this.
func (r *report) features() {
	text, found := r.identifyOption("features")
	if !found {
		return
	}
	features := r.featuresOf(toInt(text))
	if features == nil {
		return
	}
	r.line(1, "Channel features (horizontal, vertical, left and right diagonals, average)", "")
	for _, c := range r.labels("Channel %d") {
		r.line(2, c.name, "")
		f := features(c.channel)
		for i, texts := range r.featureTexts(&f) {
			r.line(3, featureNames[i], "")
			r.WriteString("        " + strings.Join(texts, ", ") + "\n")
		}
	}
}

// outline writes the clipping path. It also writes the smallest shapes around the object in the image, if the user selected this.
func (r *report) outline() {
	if path, found := r.clippingPath(); found {
		r.line(1, "Clipping path", "\n%s", path)
	}
	if text, _ := r.identifyOption("convex-hull"); !isTrue(text) {
		return
	}
	if hull := hullOf(r.Session, r.Picture); len(hull) > 0 {
		r.line(1, "Convex hull", "%s", pointTexts(hull))
	}
	if box := smallestBox(r.Session, r.Picture); box != "" {
		r.line(1, "Minimum bounding box", "%s", box)
	}
}

// locations writes the positions of the highest or the lowest samples of each channel.
//
// Parameters:
//   - l: the settings.
func (r *report) locations(l location) {
	fmt.Fprintf(r, "Channel %s locations:\n", l.name)
	for _, c := range r.labels("Channel") {
		target, points := statistics.Locations(r.Image, r.Offset(c.channel), l.lowest, exact, l.limit)
		fmt.Fprintf(r, "  %s: %s (%s)", c.name, r.long(target), r.long(target/raster.Max))
		for _, p := range points {
			fmt.Fprintf(r, " %d,%d", p.X, p.Y)
		}
		r.WriteByte('\n')
	}
}

// exact is the tolerance to find equal samples.
const exact = 1e-12

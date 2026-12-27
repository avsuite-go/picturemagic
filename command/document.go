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

// Changed: ported to Go from coders/json.c and coders/yaml.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/notation"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// document makes the information about an image for the formats JSON and YAML.
type document struct {
	facts
	*dialect
	image *notation.Group
}

// dialect has the differences between the two formats.
type dialect struct {
	prefix  string // The first part of the names of its options, such as "json:".
	overall string // The name for the statistics of all channels.
	path    string // The name for the clipping path.
	size    func(v int) string
	mode    func(os.FileMode) string
	depths  func(raster.Channel) raster.Channel // The channel whose depth ImageMagick writes.
	empty   bool                                // A channel that is missing has an infinite range. If not, its range is from 0 to 0.
	records recordRules
	write   func([]*notation.Group) string
}

// dialects has the formats that [document] writes.
var dialects = map[string]*dialect{
	"JSON": {
		prefix: "json:", overall: "Overall", path: "clipping path", write: notation.JSON,
		size:    func(v int) string { return fmt.Sprint(v) },
		mode:    func(m os.FileMode) string { return strings.TrimLeft(fmt.Sprintf("%03o", m), "0") },
		depths:  func(c raster.Channel) raster.Channel { return c },
		records: recordRules{next: 0, long: true},
	},
	"YAML": {
		prefix: "yaml:", overall: "overall", path: "clippingPath", write: notation.YAML,
		size:    func(v int) string { return short(float64(v)) },
		mode:    func(m os.FileMode) string { return fmt.Sprintf("%03o", m) },
		depths:  mixedDepth,
		empty:   true,
		records: recordRules{next: 1},
	},
}

// mixedDepth returns the channel whose depth the C program writes to YAML. It uses the bits of a selection of channels as the numbers of
// the channels. Thus the depth of the red channel is the depth of the green channel, and so on.
func mixedDepth(c raster.Channel) raster.Channel {
	switch c {
	case raster.Red:
		return raster.Green
	case raster.Green:
		return raster.Blue
	case raster.Blue, raster.Alpha:
		return raster.Alpha
	}
	return raster.Index // There is no such channel.
}

// init registers the formats. The session writes them itself, because it needs the settings. These functions are for other programs.
func init() {
	for name, d := range dialects {
		format.Register(&format.Format{Name: name, Description: "The image format and characteristics",
			MIME: "application/" + strings.TrimSuffix(d.prefix, ":"),
			Encode: func(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
				s := &Session{start: time.Now()}
				pictures := make([]*Picture, len(images))
				for i, m := range images {
					pictures[i] = &Picture{Image: m, Scene: i}
				}
				return s.writeDocument(w, pictures, len(pictures), d)
			}})
	}
}

// writeDocument writes the information about some images.
//
// Parameters:
//   - w: the destination.
//   - images: the images.
//   - scenes: the number of images in the list. It can be more than in this file.
//   - d: the format.
func (s *Session) writeDocument(w io.Writer, images []*Picture, scenes int, d *dialect) error {
	var list []*notation.Group
	for _, p := range images {
		p = p.Clone()
		p.Mode = 0
		if info, err := os.Stat(p.File); err == nil && info.Mode().IsRegular() {
			p.Mode = info.Mode() // The permissions are those of the new file.
		}
		r := &document{facts: facts{s, p, scenes}, dialect: d, image: &notation.Group{}}
		group, err := r.all()
		if err != nil {
			return err
		}
		list = append(list, group)
	}
	_, err := io.WriteString(w, d.write(list))
	return err
}

// option returns the value of an option for these formats, such as "json:locate" or "identify:locate".
func (d *document) option(name string) (string, bool) {
	if v, found := d.identifyOption(name); found {
		return v, true
	}
	return d.Setting(d.Picture, d.prefix+name)
}

// all returns all information about the image.
func (d *document) all() (*notation.Group, error) {
	version := 1.0
	if text, found := d.Setting(d.Picture, d.prefix+"version"); found {
		version, _ = number.Parse(text)
	}
	result := &notation.Group{}
	if version >= 1 {
		result.Add("version", notation.Word(fmt.Sprintf("%.1f", version)))
	}
	d.file()
	d.types(version)
	d.locations()
	if err := d.samples(); err != nil {
		return nil, err
	}
	d.palette()
	d.settings()
	d.tables()
	d.costs()
	return result.Add("image", d.image), nil
}

// text adds a text to the information about the image.
func (d *document) text(name, value string) { d.image.Add(name, notation.Text(value)) }

// word adds a text that never needs an escape.
func (d *document) word(name, value string) { d.image.Add(name, notation.Word(value)) }

// plain adds a number or a logical value.
func (d *document) plain(name, value string) { d.image.Add(name, notation.Plain(value)) }

// numberGroup returns a group of numbers.
//
// Parameters:
//   - names: the names, with spaces between them.
//   - values: the numbers.
func numberGroup(names string, values ...string) *notation.Group {
	g := &notation.Group{}
	for i, name := range strings.Fields(names) {
		g.Add(name, notation.Plain(values[i]))
	}
	return g
}

// integerGroup returns a group of integers. For the parameters, refer to [numberGroup].
func integerGroup(names string, values ...int) *notation.Group {
	g := &notation.Group{}
	for i, name := range strings.Fields(names) {
		g.Add(name, notation.Int(values[i]))
	}
	return g
}

// file adds the information about the file and the size of the image.
func (d *document) file() {
	name := d.Source
	if name == "" {
		name = d.File
	}
	d.text("name", name)
	if name != d.File {
		d.text("baseName", baseName(d.Picture))
	}
	if d.Mode != 0 {
		d.plain("permissions", d.mode(d.Mode.Perm()))
	}
	d.text("format", d.Format)
	if f := format.Find(d.Format); f != nil {
		d.text("formatDescription", f.Description)
		if f.MIME != "" {
			d.text("mimeType", f.MIME)
		}
	}
	d.text("class", class(d.Picture))
	position := d.position()
	d.image.Add("geometry", numberGroup("width height x y", d.size(d.Width()), d.size(d.Height()), d.size(position.X), d.size(position.Y)))
	if x, y := d.Resolution.X, d.Resolution.Y; x != 0 && y != 0 {
		d.image.Add("resolution", numberGroup("x y", short(x), short(y)))
		d.image.Add("printSize", numberGroup("x y", d.long(float64(d.Width())/x), d.long(float64(d.Height())/y)))
	}
	d.text("units", d.Resolution.Unit.String())
}

// types adds the types of the image.
//
// Parameters:
//   - version: the version of the layout.
func (d *document) types(version float64) {
	kind := statistics.Type(d.Image)
	d.text("type", kind.String())
	if d.Type != kind {
		d.text("baseType", d.Type.String())
	}
	name := "endianness"
	if version < 1 {
		name = "endianess"
	}
	d.text(name, d.endian())
}

// labels gives names to the channels. A channel that is not in the image is also there.
func (d *document) labels() []label {
	names := []string{"red", "green", "blue"}
	switch {
	case d.Space.IsGray():
		names = []string{"gray"}
	case d.Space == raster.CMYK:
		names = []string{"cyan", "magenta", "yellow", "black"}
	}
	var result []label
	if d.Has(raster.Alpha) {
		result = append(result, label{"alpha", raster.Alpha})
	}
	for i, name := range names {
		result = append(result, label{name, raster.Channel(i)})
	}
	return result
}

// channels adds a group with a group for each channel.
//
// Parameters:
//   - name: the name of the group.
//   - describe: the function that returns the group for a channel.
func (d *document) channels(name string, describe func(raster.Channel) *notation.Group) {
	group, labels := &notation.Group{}, d.labels()
	for i, c := range labels {
		g := describe(c.channel)
		g.Loose = i+1 < len(labels)
		group.Add(c.name, g)
	}
	d.image.Add(name, group)
}

// locations adds the positions of the highest or the lowest samples, if the user selected this.
func (d *document) locations() {
	l, found := d.locate(d.option)
	if !found {
		return
	}
	d.channels("channel"+l.name, func(c raster.Channel) *notation.Group {
		if !d.Has(c) {
			return numberGroup("intensity", "0")
		}
		const tolerance = 0.5
		target, points := statistics.Locations(d.Image, d.Offset(c), l.lowest, tolerance, l.limit)
		g := numberGroup("intensity", d.long((1.0/raster.Max)*target))
		for i, p := range points {
			g.Add(fmt.Sprint("location", i), integerGroup("x y", p.X, p.Y))
		}
		return g
	})
}

// samples adds the statistics of the samples.
func (d *document) samples() error {
	d.text("colorspace", d.Space.String())
	d.plain("depth", fmt.Sprint(statistics.Depth(d.Image, d.Selection)))
	d.plain("baseDepth", fmt.Sprint(d.Depth))
	s := statistics.Of(d.Image, d.Selection)
	values := func(c raster.Channel) statistics.Values {
		for _, v := range s.Channels {
			if v.Channel == c {
				return v.Values
			}
		}
		return statistics.Values{Depth: 1, Min: math.MaxFloat64, Max: -math.MaxFloat64}
	}
	depths := &notation.Group{}
	for _, c := range d.labels() {
		depths.Add(c.name, notation.Int(values(d.depths(c.channel)).Depth))
	}
	d.image.Add("channelDepth", depths)
	pixels := d.Width() * d.Height()
	if len(s.Channels) == 0 {
		pixels = 0
	}
	d.plain("pixels", fmt.Sprint(pixels))
	if !d.Space.IsGray() {
		d.image.Add("imageStatistics", (&notation.Group{}).Add(d.overall, d.values(s.Overall)))
	}
	d.channels("channelStatistics", func(c raster.Channel) *notation.Group { return d.values(values(c)) })
	if _, found := d.option("moments"); found {
		if err := d.moments(); err != nil {
			return err
		}
	}
	if text, found := d.option("features"); found {
		d.features(max(toInt(text), 1))
	}
	if d.Space == raster.CMYK {
		d.word("totalInkDensity", d.inkText())
	}
	return nil
}

// values returns the group for the statistics of a channel.
func (d *document) values(v statistics.Values) *notation.Group {
	if v.Min > v.Max && !d.empty {
		v.Min, v.Max = 0, 0
	}
	scale := d.scale()
	return numberGroup("min max mean median standardDeviation kurtosis skewness entropy",
		d.long(float64(float32(scale*v.Min))), d.long(float64(float32(scale*v.Max))), d.long(scale*v.Mean), d.long(scale*v.Median),
		d.long(scale*v.Deviation), d.long(v.Kurtosis), d.long(v.Skewness), d.long(v.Entropy))
}

// moments adds the shape of the light in the channels, and the perceptual hash.
func (d *document) moments() error {
	shape, _ := d.shapes()
	d.channels("channelMoments", func(c raster.Channel) *notation.Group {
		s := shape(c)
		g := (&notation.Group{}).Add("centroid", numberGroup("x y", d.long(s.Center.X), d.long(s.Center.Y))).
			Add("ellipseSemiMajorMinorAxis", numberGroup("x y", d.long(s.Axes.X), d.long(s.Axes.Y))).
			Add("ellipseAngle", notation.Plain(d.long(s.Angle))).
			Add("ellipseEccentricity", notation.Plain(d.long(s.Eccentricity))).
			Add("ellipseIntensity", notation.Plain(d.long(s.Intensity)))
		for i, v := range s.Invariants {
			g.Add(fmt.Sprint("I", i+1), notation.Plain(d.long(v)))
		}
		return g
	})
	names, hash, err := d.hash()
	if err != nil {
		return err
	}
	group := &notation.Group{}
	group.Add("colorspaces", convert[notation.Words](names))
	for _, c := range d.Channels() {
		g := &notation.Group{}
		for i, texts := range hash(c) {
			g.Add(fmt.Sprint("PH", i+1), convert[notation.Numbers](texts))
		}
		group.Add(fmt.Sprint("Channel", int(c)), g)
	}
	d.image.Add("channelPerceptualHash", group)
	return nil
}

// convert returns texts as a list of values.
func convert[L ~[]T, T ~string](texts []string) L {
	list := make(L, len(texts))
	for i, text := range texts {
		list[i] = T(text)
	}
	return list
}

// features adds the texture of the channels.
//
// Parameters:
//   - distance: the distance between two neighbors, in pixels.
func (d *document) features(distance int) {
	features := d.featuresOf(distance)
	if features == nil {
		return
	}
	d.channels("channelFeatures", func(c raster.Channel) *notation.Group {
		g, f := &notation.Group{}, features(c)
		for i, texts := range d.featureTexts(&f) {
			g.Add(joined(featureNames[i]), numberGroup("horizontal vertical leftDiagonal rightDiagonal average", texts...))
		}
		return g
	})
}

// joined returns a name without spaces, such as "sumAverage" for "Sum Average".
func joined(name string) string {
	words := strings.Fields(name)
	words[0] = strings.ToLower(words[0])
	for i, w := range words {
		if i > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, "")
}

// palette adds the first transparent color and the palette.
func (d *document) palette() {
	if c, found := d.clear(); found {
		d.image.Add("alpha", notation.Color(c.Hex()))
	}
	if d.Has(raster.Index) {
		d.plain("colormapEntries", fmt.Sprint(len(d.Palette)))
		palette := make(notation.Colors, len(d.Palette))
		for i, c := range d.Palette {
			palette[i] = notation.Color(colors.Spec{Color: c, Space: d.Space, Depth: d.Depth, HasAlpha: true}.Hex())
		}
		d.image.Add("colormap", palette)
	}
}

// settings adds the values that belong to the image.
func (d *document) settings() {
	d.text("renderingIntent", d.Intent.String())
	if d.Gamma != 0 {
		d.plain("gamma", short(d.Gamma))
	}
	if c := d.Primaries(); c != (raster.Primaries{}) {
		point := func(p raster.Point) *notation.Group { return numberGroup("x y", short(p.X), short(p.Y)) }
		d.image.Add("chromaticity", (&notation.Group{}).Add("redPrimary", point(c.Red)).Add("greenPrimary", point(c.Green)).
			Add("bluePrimary", point(c.Blue)).Add("whitePrimary", point(c.White)))
	}
	if t := d.Tile; t.Width*t.Height != 0 {
		d.image.Add("tileGeometry", integerGroup("width height x y", t.Width, t.Height, t.X, t.Y))
	}
	for _, c := range d.colors() {
		d.image.Add(strings.ToLower(c.name)+"Color", notation.Color(c.Hex()))
	}
	d.text("interlace", d.value("interlace"))
	d.text("intensity", d.Intensity.String())
	d.text("compose", d.value("compose"))
	if p := d.Page; p != (raster.Page{}) {
		d.image.Add("pageGeometry", integerGroup("width height x y", p.Width, p.Height, p.X, p.Y))
		if p.X != 0 || p.Y != 0 {
			d.word("originGeometry", fmt.Sprintf("%+d%+d", p.X, p.Y))
		}
	}
	a := d.Animation
	d.text("dispose", a.Dispose.String())
	if a.Delay != 0 {
		d.word("delay", fmt.Sprintf("%dx%d", a.Delay, a.Ticks))
	}
	if a.Iterations != 1 {
		d.plain("iterations", fmt.Sprint(a.Iterations))
	}
	if d.scenes > 1 || d.Scene != 0 {
		d.plain("scene", fmt.Sprint(d.Scene))
	}
	if d.scenes > 1 {
		d.plain("scenes", fmt.Sprint(d.scenes))
	}
	d.text("compression", d.Compression.String())
	if d.Quality != 0 {
		d.plain("quality", fmt.Sprint(d.Quality))
	}
	d.text("orientation", d.Orientation.String())
}

// table adds a list of texts with names.
//
// Parameters:
//   - name: the name of the list.
//   - table: the texts.
func (d *document) table(name string, table raster.Properties) {
	if table.Len() == 0 {
		return
	}
	g := &notation.Group{}
	for name, value := range sorted(&table) {
		g.Add(name, notation.Text(value))
	}
	d.image.Add(name, g)
}

// tables adds the profiles, the properties and the other values with names.
func (d *document) tables() {
	d.table("properties", d.properties())
	if path, found := d.clippingPath(); found {
		d.text(d.dialect.path, path)
	}
	if d.Profiles.Len() > 0 {
		profiles := &notation.Group{}
		for name, data := range sorted(&d.Profiles) {
			g := &notation.Group{}
			if strings.EqualFold(name, "iptc") {
				for _, r := range d.records.read(data) {
					g.AddTo(notation.Word(r.name), r.value())
				}
			}
			profiles.Add(name, g.Add("length", notation.Int(len(data))))
		}
		d.image.Add("profiles", profiles)
	}
	d.table("artifacts", d.Artifacts)
	d.table("registry", d.registry)
}

// costs adds the size of the image and the time that the program used.
func (d *document) costs() {
	d.plain("tainted", fmt.Sprint(d.Tainted))
	d.text("filesize", formatSize(d.Bytes, false, "B", 6))
	pixels := int64(d.Width()) * int64(d.Height())
	d.text("numberPixels", formatSize(pixels, false, "", 6))
	elapsed := time.Since(d.Session.start)
	d.text("pixelsPerSecond", formatSize(int64(min(float64(pixels)/elapsed.Seconds()+0.5, math.MaxInt64/2)), false, "B", 6))
	d.word("userTime", fmt.Sprintf("%.3fu", elapsed.Seconds()))
	d.word("elapsedTime", clock(elapsed))
	d.text("version", Version)
}

// record has the texts of the IPTC records with the same number.
type record struct {
	set, number byte
	name        string
	texts       notation.Texts
}

// value returns the texts, or null if there are none.
func (r *record) value() notation.Value {
	if r.texts == nil {
		return notation.Text("")
	}
	return r.texts
}

// recordRules has the differences between the readers for the IPTC profile.
type recordRules struct {
	next int  // The number of bytes after an incorrect byte that the reader ignores.
	long bool // The reader permits lengths with more than two bytes, and records that end before their length.
}

// read returns the records of an IPTC profile in the order of their first text.
func (o recordRules) read(data []byte) []*record {
	const start, header = 0x1c, 5
	var list []*record
	for i := 0; i < len(data); {
		if data[i] != start {
			i += 1 + o.next
			continue
		}
		if i+header > len(data) {
			break
		}
		set, number, length := data[i+1], data[i+2], int(data[i+3])<<8|int(data[i+4])
		i += header
		if o.long && length&0x8000 != 0 {
			size := length & 0x7fff
			if size == 0 || size > 4 || i+size > len(data) {
				break
			}
			length = 0
			for _, v := range data[i : i+size] {
				length = length<<8 | int(v)
			}
			i += size
		}
		if o.long {
			length = min(length, len(data)-i)
		}
		var r *record
		for _, other := range list {
			if other.set == set && other.number == number {
				r = other
			}
		}
		if r == nil {
			name := captionName(number)
			if name == "" || o.long && set != 2 {
				name = "Unknown"
			}
			r = &record{set: set, number: number, name: fmt.Sprintf("%s[%d,%d]", name, set, number)}
			list = append(list, r)
		}
		if length > len(data)-i {
			break
		}
		text, _, _ := strings.Cut(string(data[i:i+length]), "\x00")
		r.texts = append(r.texts, textLines(text)...)
		i += length
	}
	return list
}

// textLines divides a text into its lines. If the text has control characters, the lines have the bytes as hexadecimal digits.
func textLines(text string) notation.Texts {
	var lines notation.Texts
	if !strings.ContainsFunc(text, func(c rune) bool { return c < ' ' && (c < '\t' || c > '\r') }) {
		for more := true; more; {
			end := strings.IndexAny(text, "\r\n")
			if more = end >= 0; !more {
				end = len(text)
			}
			lines = append(lines, notation.Text(text[:end]))
			text = strings.TrimPrefix(text[end:], "\r")
			text = strings.TrimPrefix(text, "\n")
		}
		return lines
	}
	const size = 20 // The number of bytes in a line.
	for start := 0; start <= len(text); start += size {
		part := text[start:min(start+size, len(text))]
		var digits, letters strings.Builder
		for i := range size {
			if i < len(part) {
				fmt.Fprintf(&digits, "%02x", part[i])
				if part[i] < ' ' || part[i] > '~' {
					letters.WriteByte('-')
				} else {
					letters.WriteByte(part[i])
				}
			} else {
				digits.WriteString("  ")
			}
			if (i+1)%4 == 0 {
				digits.WriteByte(' ')
			}
		}
		lines = append(lines, notation.Text(fmt.Sprintf("0x%08x: %s %s", start, &digits, &letters)))
	}
	return lines
}

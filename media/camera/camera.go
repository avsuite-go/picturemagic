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

// Changed: ported to Go from coders/dng.c in ImageMagick 7.1.2-39.

// Package camera reads the raw files of digital cameras, such as DNG, CR2, NEF and ARW.
//
// The file DETAILS.md of the package gives the technical information.
package camera

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/media/internal/libraw"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	const (
		canon, hasselblad = "Canon Digital Camera Raw Format", "Hasselblad CFV/H3D39II Raw Format"
		kodak, nikon      = "Kodak Digital Camera Raw Format", "Nikon Digital SLR Camera Raw Format"
	)
	for _, f := range []struct {
		name, description string
		starts            []string // The files can start with these texts. A dot can be any byte.
	}{
		{"3FR", hasselblad, nil},
		{"ARW", "Sony Alpha Raw Format", nil},
		{"CR2", canon, []string{"MM\x00*\x00\x10\x00\x00RC\x02", "II*\x00\x10\x00\x00\x00CR\x02"}},
		{"CR3", canon, []string{"....ftypcrx "}},
		{"CRW", canon, []string{"II\x1a\x00\x00\x00HEAPCCDR"}},
		{"DCR", kodak, nil},
		{"DCRAW", "Raw Photo Decoder (dcraw)", nil},
		{"DNG", "Digital Negative Raw Format", nil},
		{"ERF", "Epson Raw Format", nil},
		{"FFF", hasselblad, nil},
		{"IIQ", "Phase One Raw Format", nil},
		{"K25", kodak, nil},
		{"KDC", kodak, nil},
		{"MDC", "Minolta Digital Camera Raw Format", nil},
		{"MEF", "Mamiya Raw Format", nil},
		{"MOS", "Aptus Leaf Raw Format", nil},
		{"MRW", "Sony (Minolta) Raw Format", []string{"\x00MRM"}},
		{"NEF", nikon, nil},
		{"NRW", nikon, nil},
		{"ORF", "Olympus Digital Camera Raw Format", []string{"IIRO\x08\x00\x00\x00"}},
		{"PEF", "Pentax Electronic Raw Format", nil},
		{"RAF", "Fuji CCD-RAW Graphic Raw Format", []string{"FUJIFILMCCD-RAW "}},
		{"RAW", "Raw", []string{"IIU\x00\x08\x00\x00\x00", "MM\x00*\x00\x00\x00\x12APPLEDNG"}},
		{"RMF", "Raw Media Format", nil},
		{"RW2", "Panasonic Lumix Raw Format", []string{"IIU\x00\x18\x00\x00\x00"}},
		{"RWL", "Leica Raw Format", nil},
		{"SR2", "Sony Raw Format 2", nil},
		{"SRF", "Sony Raw Format", nil},
		{"SRW", "Samsung Raw Format", nil},
		{"STI", "Sinar CaptureShop Raw Format", nil},
	} {
		entry := &format.Format{Name: f.name, Module: "DNG", Description: f.description, Explicit: true, Decode: decode}
		if f.starts != nil {
			entry.Detect = func(start []byte) bool { return startsWith(start, f.starts) }
		}
		format.Register(entry)
	}
	format.Register(&format.Format{Name: "X3F", Module: "DNG", Description: "Sigma Camera RAW Format", Explicit: true})
}

// startsWith tells if a file starts with one of some texts.
//
// Parameters:
//   - start: the start of the file.
//   - texts: the texts. A dot can be any byte.
func startsWith(start []byte, texts []string) bool {
	for _, text := range texts {
		skip := len(text) - len(strings.TrimLeft(text, "."))
		if len(start) >= len(text) && bytes.HasPrefix(start[skip:], []byte(text[skip:])) {
			return true
		}
	}
	return false
}

// reader makes images from a raw file.
type reader struct {
	o    *format.DecodeOptions
	file *libraw.File
	size int // The size of the file.
}

// decode reads the picture or the thumbnails of a file.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	file, err := libraw.Open(data)
	if err != nil {
		return nil, err
	}
	r := &reader{o: o, file: file, size: len(data)}
	if format.Enabled(&o.Defines, "dng:read-thumbnails") {
		return r.thumbnails()
	}
	m, err := r.picture()
	if err != nil {
		return nil, err
	}
	m.Page = raster.Page{Width: file.RawWidth, Height: file.RawHeight, X: file.Left, Y: file.Top}
	m.Orientation = orientation(file.Flip)
	if format.Enabled(&o.Defines, "dng:read-thumbnail") {
		r.addThumbnail(m)
	}
	r.addProfiles(m)
	r.addProperties(m)
	return []*raster.Image{m}, nil
}

// orientation gives the usual number of an orientation.
//
// Parameters:
//   - flip: the number in LibRaw, which has the numbers 5 and 8 for different orientations.
func orientation(flip int) raster.Orientation {
	switch {
	case flip == 5:
		return raster.LeftBottom
	case flip == 8:
		return raster.LeftTop
	case flip < 0 || flip > 8:
		return 0
	}
	return raster.Orientation(flip)
}

// define returns a setting with a name such as "use-camera-wb". The older names have underscores.
//
// Parameters:
//   - name: the name without the text "dng:".
func (r *reader) define(name string) (string, bool) {
	name = "dng:" + name
	if _, found := r.o.Defines.Get(name); !found {
		name = strings.ReplaceAll(name, "-", "_")
	}
	_, found := r.o.Defines.Get(name)
	return name, found
}

// options changes the settings of the user to options for the decoder.
func (r *reader) options() libraw.Options {
	options := libraw.DefaultOptions()
	options.CameraWhiteBalance = true
	for name, to := range map[string]*bool{"use-camera-wb": &options.CameraWhiteBalance, "use-auto-wb": &options.AutoWhiteBalance,
		"no-auto-bright": &options.NoAutoBright} {
		if name, found := r.define(name); found {
			*to = format.Enabled(&r.o.Defines, name)
		}
	}
	for name, to := range map[string]*int{"max-raw-memory": &options.MaxMemory, "output-color": &options.OutputColor,
		"interpolation-quality": &options.Quality} {
		if name, found := r.define(name); found {
			*to, _ = format.Integer(&r.o.Defines, name)
			options.NoInterpolation = options.NoInterpolation || to == &options.Quality && *to == -1
		}
	}
	return options
}

// picture decodes the picture.
func (r *reader) picture() (*raster.Image, error) {
	trial := *r.o // The size of the final picture can be different.
	if err := trial.Reserve(1, r.file.Width, r.file.Height, 3); err != nil {
		return nil, err
	}
	options := r.options()
	p, err := r.file.Decode(options)
	if err != nil {
		return nil, err
	}
	space := raster.SRGB
	if options.OutputColor == outputXYZ {
		space = raster.XYZ
	}
	m, err := newImage(r.o, p.Width, p.Height, p.Colors, p.Samples, space)
	if err == nil && space == raster.XYZ {
		m.Chromaticities = new(raster.SRGBPrimaries) // As in ImageMagick, the image keeps the usual colors.
	}
	return m, err
}

// outputXYZ is the number of the color space XYZ in the setting "dng:output-color".
const outputXYZ = 5

// newImage makes an image from integer samples.
//
// Parameters:
//   - o: the options with the limits.
//   - width, height: the size.
//   - colors: the number of samples for each pixel. The last one of 2 or 4 samples is the alpha channel.
//   - samples: the samples.
//   - space: the color space, if there are three colors or more.
func newImage[T uint8 | uint16](o *format.DecodeOptions, width, height, colors int, samples []T, space raster.Colorspace) (*raster.Image, error) {
	if colors < 1 || colors > 4 || len(samples) < width*height*colors {
		return nil, fmt.Errorf("%w: the number of samples is not correct", format.ErrCorrupt)
	}
	if colors < 3 {
		space = raster.GRAY
	}
	var more []raster.Channel
	if colors%2 == 0 {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	top := uint64(^T(0))
	if m.Depth = 8; top > 0xff {
		m.Depth = 16
	}
	parallel.Rows(height, func(from, to int) {
		for y := from; y < to; y++ {
			row := m.Row(y)
			for i, v := range samples[y*width*colors:][:width*colors] {
				row[i] = raster.FromRange(uint64(v), top)
			}
		}
	})
	return m, nil
}

// thumbnails gives all thumbnails of the file.
func (r *reader) thumbnails() ([]*raster.Image, error) {
	if r.file.Thumbnails == 0 {
		return nil, fmt.Errorf("%w: the file has no thumbnail", format.ErrCorrupt)
	}
	var list []*raster.Image
	for i := range r.file.Thumbnails {
		t, err := r.file.ThumbnailAt(i)
		if err != nil {
			return nil, err
		}
		if t.Format != libraw.ThumbnailBitmap {
			images, err := format.Decode(t.Data, "", &format.DecodeOptions{Limits: r.o.Limits})
			if err != nil {
				return nil, err
			}
			list = append(list, images...)
			continue
		}
		if t.Colors != 1 && t.Colors != 3 {
			return nil, fmt.Errorf("%w: a thumbnail with %d colors", format.ErrUnsupported, t.Colors)
		}
		m, err := newImage(r.o, t.Width, t.Height, t.Colors, t.Data, raster.SRGB)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

// addThumbnail stores the selected thumbnail as a profile. A damaged thumbnail has no effect.
//
// Parameters:
//   - m: the image.
func (r *reader) addThumbnail(m *raster.Image) {
	t, err := r.file.Thumbnail()
	if err != nil {
		return
	}
	switch t.Format {
	case libraw.ThumbnailJPEG:
		m.Properties.Set("dng:thumbnail.type", "jpeg")
	case libraw.ThumbnailBitmap:
		m.Properties.Set("dng:thumbnail.type", "bitmap")
		m.Properties.Set("dng:thumbnail.bits", "8")
		m.Properties.Set("dng:thumbnail.colors", fmt.Sprint(t.Colors))
		m.Properties.Set("dng:thumbnail.geometry", fmt.Sprintf("%dx%d", t.Width, t.Height))
	default:
		return
	}
	m.SetProfile("dng:thumbnail", t.Data)
}

// addProfiles copies the color profile and the XMP data.
//
// Parameters:
//   - m: the image.
func (r *reader) addProfiles(m *raster.Image) {
	if n := len(r.file.ICC); n > 0 && n <= r.size {
		m.SetProfile("icc", r.file.ICC)
	}
	if n := len(r.file.XMP) + 1; n > 1 && n <= r.size {
		m.SetProfile("xmp", append(bytes.Clone(r.file.XMP), 0)) // The C program also has the zero.
	}
}

// addProperties stores the settings of the camera as properties.
//
// Parameters:
//   - m: the image.
func (r *reader) addProperties(m *raster.Image) {
	f, lens := r.file, &r.file.Lens
	set := func(name, text string, values ...any) { m.Properties.Set("dng:"+name, fmt.Sprintf(text, values...)) }
	set("make", "%s", f.Maker)
	set("camera.model.name", "%s", f.Model)
	if f.Time != 0 {
		set("create.date", "%s", time.Unix(f.Time, 0).UTC().Format("2006-01-02T15:04:05-07:00"))
	}
	set("iso.setting", "%.0f", f.ISO)
	set("software", "%s", f.Software)
	if f.Serial != "" {
		set("serial.number", "%s", f.Serial)
	}
	if f.Shutter >= 1 {
		set("exposure.time", "%.6g", f.Shutter)
	} else if f.Shutter > 0 {
		set("exposure.time", "1/%.0f", 1/float64(f.Shutter))
	}
	set("f.number", "%.1f", f.Aperture)
	set("max.aperture.value", "%.1f", lens.MaxAperture)
	set("focal.length", "%.1f mm", f.FocalLength)
	set("wb.rb.levels", "%.6g %.6g %.6g %.6g", f.Balance[0], f.Balance[2], f.Balance[1], f.Balance[3])
	set("lens.type", "%s", lens.Features)
	set("lens", "%.1f-%.1fmm f/%.1f-%.1f", lens.MinFocal, lens.MaxFocal, lens.ApertureAtMinFocal, lens.ApertureAtMaxFocal)
	set("lens.f.stops", "%.2f", lens.Stops)
	set("min.focal.length", "%.1f mm", lens.MinFocal)
	set("max.focal.length", "%.1f mm", lens.MaxFocal)
	set("max.aperture.at.min.focal", "%.1f", lens.ApertureAtMinFocal)
	set("max.aperture.at.max.focal", "%.1f", lens.ApertureAtMaxFocal)
	set("focal.length.in.35mm.format", "%d mm", f.FocalLength35mm)
	if g := f.GPS; g != nil {
		set("gps.latitude", "%s", angle(g.Latitude, g.LatitudeRef, "NS"))
		set("gps.longitude", "%s", angle(g.Longitude, g.LongitudeRef, "EW"))
		altitude := g.Altitude
		if g.Below {
			altitude = -altitude
		}
		set("gps.altitude", "%.1f m", altitude)
	}
}

// angle writes a latitude or a longitude as text.
//
// Parameters:
//   - v: the degrees, the minutes and the seconds.
//   - direction: the letter of the direction.
//   - known: the letters that are correct.
func angle(v [3]float32, direction byte, known string) string {
	text := fmt.Sprintf("%.0f deg %.0f' %.2f\"", v[0], v[1], v[2])
	if direction != 0 && strings.IndexByte(known, direction) >= 0 {
		text += " " + string(rune(direction))
	}
	return text
}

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

// Changed: ported to Go from MagickCore/constitute.c in ImageMagick 7.1.2-39.

package metadata

import (
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Load makes the properties for the Exif and XMP profiles. Then it copies the orientation, the resolution, the primary colors and
// the gamma to the fields of the image, and removes the properties for them.
//
// Parameters:
//   - m: the image. It changes.
//   - exif: permits the values of the Exif profile for the fields of the image.
//   - tiff: permits the values of the XMP profile whose names start with "tiff:".
func Load(m *raster.Image, exif, tiff bool) {
	addExif(&m.Metadata)
	addXMP(&m.Metadata)
	l := loader{m: m}
	if exif {
		l.sources = append(l.sources, "exif:")
	}
	if tiff {
		l.sources = append(l.sources, "tiff:")
	}
	l.setOrientation()
	l.setResolution()
	if exif {
		l.setPrimaries()
		l.setGamma()
	}
}

// addExif makes a property for each tag of the Exif profile. A property that is already there does not change.
func addExif(m *raster.Metadata) {
	profile, _ := m.Profiles.Get("exif")
	e, found := findExif(profile)
	if !found {
		return
	}
	for t := range e.all {
		name, known := names[t.number]
		if !known {
			name = "unknown"
		} else if t.thumbnail {
			name = "exif:Thumbnail." + name
		} else {
			name = "exif:" + name
		}
		if _, found := m.Properties.Get(name); found {
			continue
		}
		if value, found := t.text(e.order); found {
			m.Properties.Set(name, value)
		}
	}
}

// loader copies properties to the fields of an image.
type loader struct {
	m       *raster.Image
	sources []string // The start of the names of the properties. The first one has priority.
}

// setOrientation sets the orientation.
func (l loader) setOrientation() {
	for _, source := range l.sources {
		if text, found := l.m.Properties.Get(source + "Orientation"); found {
			n, _ := number.Parse(text)
			l.m.Orientation = raster.OrientationUnknown
			if n >= 1 && n < float64(raster.LeftBottom+1) {
				l.m.Orientation = raster.Orientation(n)
			}
			l.m.Properties.Delete(source + "Orientation")
			return
		}
	}
}

// setResolution sets the resolution and its unit. The two directions must be there.
func (l loader) setResolution() {
	p := &l.m.Properties
	for _, source := range l.sources {
		x, foundX := p.Get(source + "XResolution")
		y, foundY := p.Get(source + "YResolution")
		if !foundX && !foundY {
			continue
		}
		if !foundX || !foundY {
			return
		}
		r := &l.m.Resolution
		r.X, r.Y = quotient(x, r.X), quotient(y, r.Y)
		unit, _ := p.Get(source + "ResolutionUnit")
		switch strings.ToLower(unit) {
		case "1", "undefined":
			r.Unit = raster.UnitUnknown
		case "2", "pixelsperinch":
			r.Unit = raster.PixelsPerInch
		case "3", "pixelspercentimeter":
			r.Unit = raster.PixelsPerCentimeter
		}
		for _, name := range []string{"XResolution", "YResolution", "ResolutionUnit"} {
			p.Delete(source + name)
		}
		return
	}
}

// quotient reads a fraction such as "3000/10". As in ImageMagick, a number without a denominator has no effect.
//
// Parameters:
//   - text: the fraction.
//   - usual: the result if the fraction is not correct.
func quotient(text string, usual float64) float64 {
	v, _ := geometry.Parse(text)
	switch {
	case strings.Contains(text, ","):
		return v.Rho + v.Sigma/1000
	case v.Sigma != 0:
		return v.Rho / v.Sigma
	}
	return usual
}

// rationals reads a list of numbers such as "22/10, 3". The result is nil if the number of numbers is different, or if one of
// them is not correct.
//
// Parameters:
//   - text: the list.
//   - count: the number of numbers.
func rationals(text string, count int) []float64 {
	parts := strings.Split(text, ",")
	if len(parts) != count {
		return nil
	}
	values := make([]float64, count)
	for i, part := range parts {
		numerator, denominator, found := strings.Cut(strings.TrimSpace(part), "/")
		if !found {
			denominator = "1"
		}
		a, err1 := strconv.ParseFloat(numerator, 64)
		b, err2 := strconv.ParseFloat(denominator, 64)
		values[i] = a / b
		if err1 != nil || err2 != nil || b == 0 || math.IsNaN(values[i]) || math.IsInf(values[i], 0) {
			return nil
		}
	}
	return values
}

// hasPNGColors tells if the image comes from a PNG file with a different source for the colors. Such a source has priority.
//
// Parameters:
//   - chunk: the name of the property for the usual source.
func (l loader) hasPNGColors(chunk string) bool {
	for _, name := range []string{chunk, "png:sRGB", "png:iCCP"} {
		if _, found := l.m.Properties.Get(name); found {
			return true
		}
	}
	return false
}

// setPrimaries sets the positions of white and of the primary colors.
func (l loader) setPrimaries() {
	if l.hasPNGColors("png:cHRM") {
		return
	}
	primaries := l.m.Primaries()
	for name, points := range map[string][]*raster.Point{
		"exif:WhitePoint":            {&primaries.White},
		"exif:PrimaryChromaticities": {&primaries.Red, &primaries.Green, &primaries.Blue},
	} {
		text, _ := l.m.Properties.Get(name)
		values := rationals(text, 2*len(points))
		if values == nil || !arePositions(values) {
			continue
		}
		for i, p := range points {
			*p = raster.Point{X: values[2*i], Y: values[2*i+1]}
		}
		l.m.Chromaticities = &primaries
		l.m.Properties.Delete(name)
	}
}

// arePositions tells if all pairs of numbers are possible on the chromaticity diagram.
func arePositions(values []float64) bool {
	for i := 0; i < len(values); i += 2 {
		if x, y := values[i], values[i+1]; x < 0 || y <= 0 || x+y > 1 {
			return false
		}
	}
	return true
}

// setGamma sets the gamma. The Exif profile has the value for a decoder, but the image has the value for an encoder.
func (l loader) setGamma() {
	if l.hasPNGColors("png:gAMA") {
		return
	}
	const limit = 100000 // A PNG file cannot contain the reciprocal of values outside of the limits.
	text, _ := l.m.Properties.Get("exif:Gamma")
	if v := rationals(text, 1); v != nil && v[0] >= limit/float64(math.MaxInt32) && v[0] <= limit {
		l.m.Gamma = 1 / v[0]
		l.m.Properties.Delete("exif:Gamma")
	}
}

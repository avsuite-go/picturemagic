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

package reftest

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// description has the parts of the JSON text of the C program that [Program.SameMetadata] examines.
type description struct {
	Gamma           float64
	RenderingIntent string
	Chromaticity    struct{ RedPrimary, GreenPrimary, BluePrimary, WhitePrimary raster.Point }
	BackgroundColor string
	Interlace       string
	Compression     string
	Orientation     string
	Units           string
	Iterations      int
	Properties      map[string]string
	Profiles        map[string]json.RawMessage
}

// calculated has the start of the names of properties that the C program calculates after it reads a file.
var calculated = []string{"date:", "exif:", "icc:", "signature", "xmp:"}

// SameMetadata compares the metadata of an image with those of the C program: the properties, the profiles, the gamma, the
// intent, the chromaticities, the background, the interlace and the compression.
//
// Parameters:
//   - got: the first image of the file.
//   - file: the file.
//   - format: the name of its format.
func (p Program) SameMetadata(t testing.TB, got *raster.Image, file []byte, format string) {
	t.Helper()
	all := []struct{ Image description }{{description{Iterations: 1}}} // The C program does not write the value 1.
	if err := json.Unmarshal(p.Run(t, file, append(firstImage(format), "json:-")...), &all); err != nil || len(all) != 1 {
		t.Fatalf("the C program gives JSON for %d images: %v", len(all), err)
	}
	want := all[0].Image
	compare := func(name, got, want string) {
		if got != want {
			t.Errorf("%s: %q, the C program has %q", name, got, want)
		}
	}
	short := func(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }
	compare("gamma", short(got.Gamma), short(want.Gamma))
	compare("intent", got.Intent.String(), want.RenderingIntent)
	c := raster.SRGBPrimaries
	switch {
	case got.Chromaticities != nil:
		c = *got.Chromaticities
	case got.Space.IsGray(), got.Space == raster.RGB, got.Space == raster.XYZ, got.Space == raster.XyY:
		// The C program has no values, but the port has nil for the usual values.
		c = raster.Primaries{}
	}
	w := want.Chromaticity
	compare("chromaticities", fmt.Sprintf("%.6g", [...]raster.Point{c.Red, c.Green, c.Blue, c.White}),
		fmt.Sprintf("%.6g", [...]raster.Point{w.RedPrimary, w.GreenPrimary, w.BluePrimary, w.WhitePrimary}))
	b := got.Background
	background := fmt.Sprintf("#%04X%04X%04X", raster.To16(b.Red), raster.To16(b.Green), raster.To16(b.Blue))
	if b.Alpha != raster.Max {
		background += fmt.Sprintf("%04X", raster.To16(b.Alpha))
	}
	compare("background", background, want.BackgroundColor)
	compare("interlace", got.Interlace.String(), want.Interlace)
	compare("compression", got.Compression.String(), want.Compression)
	compare("iterations", strconv.Itoa(got.Animation.Iterations), strconv.Itoa(want.Iterations))
	p.sameProperties(t, got, want.Properties)
	p.sameProfiles(t, got, slices.Sorted(maps.Keys(want.Profiles)), file, format)
}

// firstImage returns the arguments that let the C program read a full file and keep only the first image. The index "[0]" is not the
// same: some readers then stop before they apply the information after the image.
//
// Parameters:
//   - format: the name of the format.
func firstImage(format string) []string {
	return []string{format + ":-", "(", "-clone", "0", ")", "-delete", "0--2"}
}

// sameProperties compares the properties. It ignores those that the C program calculates.
//
// Parameters:
//   - got: the image.
//   - want: the properties of the C program.
func (p Program) sameProperties(t testing.TB, got *raster.Image, want map[string]string) {
	t.Helper()
	for name, value := range got.Properties.All {
		if w, found := want[name]; !found || w != value {
			t.Errorf("property %s: %q, the C program has %q", name, value, w)
		}
		delete(want, name)
	}
	for name, value := range want {
		if !slices.ContainsFunc(calculated, func(start string) bool { return strings.HasPrefix(name, start) }) {
			t.Errorf("the property %s of the C program is missing: %q", name, value)
		}
	}
}

// sameProfiles compares the names of the profiles, and also their contents if the C program can write them.
//
// Parameters:
//   - got: the image.
//   - names: the names of the profiles of the C program, in alphabetical order.
//   - file: the file.
//   - format: the name of its format.
func (p Program) sameProfiles(t testing.TB, got *raster.Image, names []string, file []byte, format string) {
	t.Helper()
	contents := map[string][]byte{}
	for name, data := range got.Profiles.All {
		contents[name] = data
	}
	if have := slices.Sorted(maps.Keys(contents)); !slices.Equal(have, names) {
		t.Errorf("the profiles %q, the C program has %q", have, names)
		return
	}
	for name, data := range contents {
		switch name {
		case "exif", "xmp", "iptc", "icc", "8bim":
			if want := p.Run(t, file, append(firstImage(format), name+":-")...); string(want) != string(data) {
				t.Errorf("profile %s: %.100q, the C program has %.100q", name, data, want)
			}
		}
	}
}

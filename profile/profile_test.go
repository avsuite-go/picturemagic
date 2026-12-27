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

package profile

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/imagelibs/lcms"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the names of profiles for [reftest.Profile].
const (
	screen  = "virtual/sRGB"
	gray    = "virtual/Gray22"
	lab     = "virtual/Lab4"
	xyz     = "virtual/XYZ"
	printer = "test1" // Four inks.
	device  = "test5" // Red, green and blue.
)

// write puts a profile in a file for the C program, and returns the name of the file.
func write(t testing.TB, data []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "color.icc")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// apply adds profiles to an image one after the other.
func apply(t testing.TB, m *raster.Image, o Options, profiles ...[]byte) *raster.Image {
	t.Helper()
	for _, data := range profiles {
		var err error
		if m, err = Apply(m, "icc", data, o); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// same compares the samples and the type of an image after a conversion with those of the C program.
//
// Parameters:
//   - m: the image before the conversion.
//   - o: the settings.
//   - profiles: the profiles for the image.
func same(t *testing.T, program reftest.Program, m *raster.Image, o Options, profiles ...[]byte) {
	t.Helper()
	got := apply(t, m, o, profiles...)
	args := []string{"-intent", m.Intent.String()}
	if o.BlackPoint {
		args = append(args, "-black-point-compensation")
	}
	for _, data := range profiles {
		args = append(args, "-profile", write(t, data))
	}
	if got.Space != raster.CMYK { // Without this, the C program changes the samples to SRGB when it writes them.
		args = append(args, "-set", "colorspace", "sRGB")
	}
	reftest.SamePixels(t, got, program.Apply(t, m, args...)[0], 0)
}

// link returns a device link that limits the ink of a printer.
func link(t testing.TB) []byte {
	t.Helper()
	p, err := lcms.CreateInkLimitingDeviceLink(lcms.SigCmykData, 150)
	if err != nil {
		t.Fatal(err)
	}
	data, err := p.SaveProfileToMem()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestReference compares conversions with the C program: each pair of color spaces, each intent, and a device link.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	sources := map[string]raster.Colorspace{screen: raster.SRGB, printer: raster.CMYK, gray: raster.GRAY, lab: raster.Lab, xyz: raster.XYZ}
	for from, space := range sources {
		m := reftest.Noise(t, 13, 9, space, raster.Alpha)
		for _, to := range []string{screen, printer, gray, lab, xyz, device} {
			if from != to {
				t.Run(from+"-"+to, func(t *testing.T) { same(t, program, m, Options{}, reftest.Profile(from), reftest.Profile(to)) })
			}
		}
	}
	for name, m := range reftest.Kinds(t, 7, 5) {
		t.Run(name, func(t *testing.T) { same(t, program, m, Options{}, reftest.Profile(screen), reftest.Profile(lab)) })
	}
	for _, intent := range []raster.Intent{raster.Saturation, raster.Absolute, raster.Relative} {
		for _, black := range []bool{false, true} {
			t.Run(fmt.Sprint(intent, black), func(t *testing.T) {
				m := reftest.Noise(t, 13, 9, raster.CMYK)
				m.Intent = intent
				same(t, program, m, Options{BlackPoint: black}, reftest.Profile(printer), reftest.Profile(device))
			})
		}
	}
	t.Run("link", func(t *testing.T) { same(t, program, reftest.Noise(t, 13, 9, raster.CMYK), Options{}, link(t)) })
}

// TestApply examines the metadata of the results, and makes sure that the function does not change its input.
func TestApply(t *testing.T) {
	m := reftest.Noise(t, 5, 4, raster.SRGB, raster.Alpha)
	first := apply(t, m, Options{}, reftest.Profile(screen))
	if _, found := m.Profiles.Get("icc"); found || &first.Pix[0] != &m.Pix[0] {
		t.Error("the first profile must not change the input or the samples")
	}
	if again := apply(t, first, Options{}, reftest.Profile(screen)); again != first {
		t.Error("the same profile must not change the image")
	}
	second := apply(t, first, Options{}, reftest.Profile(printer))
	data, _ := second.Profiles.Get("icc")
	if second.Space != raster.CMYK || second.Type != raster.ColorSeparationAlpha || string(data) != string(reftest.Profile(printer)) {
		t.Errorf("the color space is %v, and the type is %v", second.Space, second.Type)
	}
	if a, b := m.Offset(raster.Alpha), second.Offset(raster.Alpha); second.Pix[b] != m.Pix[a] {
		t.Errorf("alpha is %v, not %v", second.Pix[b], m.Pix[a])
	}
	linked := apply(t, reftest.Noise(t, 5, 4, raster.CMYK), Options{}, link(t))
	if _, found := linked.Profiles.Get("icc"); found {
		t.Error("the image must not keep the device link")
	}
	other, err := Apply(m, "xmp", []byte("<x/>"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := other.Profiles.Get("xmp"); !found || m.Profiles.Len() != 0 {
		t.Error("only the result must have the other profile")
	}
}

// TestRoundTrip changes colors to a color space without limits and back. It does not need the C program.
func TestRoundTrip(t *testing.T) {
	m := reftest.Noise(t, 9, 7, raster.SRGB)
	m.Intent = raster.Relative
	got := apply(t, m, Options{}, reftest.Profile(screen), reftest.Profile(xyz), reftest.Profile(screen))
	for i, v := range got.Pix {
		if math.Abs(float64(v-m.Pix[i])) > 20 {
			t.Fatalf("sample %d is %v, not %v", i, v, m.Pix[i])
		}
	}
}

// TestErrors examines profiles that an image cannot use.
func TestErrors(t *testing.T) {
	m := apply(t, reftest.Noise(t, 3, 2, raster.SRGB), Options{}, reftest.Profile(screen))
	if got, err := Apply(m, "icc", []byte("short"), Options{}); !errors.Is(err, ErrDamaged) || got != m {
		t.Errorf("a damaged profile: %v", err)
	}
	hsv := append([]byte(nil), reftest.Profile(device)...)
	copy(hsv[16:], "HSV ")
	if got, err := Apply(m, "icc", hsv, Options{}); !errors.Is(err, ErrUnsupported) || got != nil {
		t.Errorf("a profile for HSV: %v", err)
	}
	empty := append([]byte(nil), reftest.Profile(device)[:132]...)
	copy(empty[128:], "\x00\x00\x00\x00")
	if got, err := Apply(m, "icc", empty, Options{}); err == nil || got != nil && got != m {
		t.Errorf("a profile without tags: %v", err)
	}
}

// TestRemove examines the names with wildcards.
func TestRemove(t *testing.T) {
	m := reftest.Noise(t, 2, 2, raster.SRGB)
	for _, name := range []string{"icc", "iptc", "exif", "other"} {
		m.SetProfile(name, []byte("\x1c\x02data"))
	}
	for names, want := range map[string]string{"*": "", "ICC": "exif iptc other", "i*,other": "exif", "!icc,*": "icc", "x": "exif icc iptc other"} {
		var left []string
		for _, name := range []string{"exif", "icc", "iptc", "other"} {
			if _, found := Remove(m, names).Profiles.Get(name); found {
				left = append(left, name)
			}
		}
		if got := strings.Join(left, " "); got != want {
			t.Errorf("%s: the image keeps %q, not %q", names, got, want)
		}
	}
}

// TestTexts examines the properties of a profile.
func TestTexts(t *testing.T) {
	m := apply(t, reftest.Noise(t, 2, 2, raster.SRGB), Options{}, reftest.Profile(printer))
	texts := Texts(&m.Metadata)
	if text, _ := texts.Get("icc:copyright"); text != "Not suitable for real use" {
		t.Errorf("the copyright is %q", text)
	}
	if texts := Texts(&raster.Metadata{}); texts.Len() != 0 {
		t.Errorf("%d texts without a profile", texts.Len())
	}
}

// FuzzApply makes sure that damaged profiles do not stop the program.
func FuzzApply(f *testing.F) {
	for _, name := range []string{screen, gray, lab, xyz, device} {
		f.Add(reftest.Profile(name))
	}
	f.Add(link(f))
	m := apply(f, reftest.Noise(f, 3, 2, raster.SRGB, raster.Alpha), Options{}, reftest.Profile(screen))
	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := Apply(m, "icc", data, Options{BlackPoint: true})
		if err != nil {
			return
		}
		Texts(&got.Metadata)
		if _, err := Apply(got, "icc", reftest.Profile(gray), Options{}); errors.Is(err, ErrDamaged) {
			t.Errorf("the image has a profile that cannot be read: %v", err)
		}
	})
}

// BenchmarkApply measures conversions of 1000×1000 pixels.
func BenchmarkApply(b *testing.B) {
	for _, c := range []struct {
		from, to string
		space    raster.Colorspace
	}{
		{screen, device, raster.SRGB}, {screen, printer, raster.SRGB}, {printer, screen, raster.CMYK}, {screen, gray, raster.SRGB},
		{screen, lab, raster.SRGB},
	} {
		b.Run(filepath.Base(c.from)+"-"+filepath.Base(c.to), func(b *testing.B) {
			m := apply(b, reftest.Noise(b, 1000, 1000, c.space), Options{}, reftest.Profile(c.from))
			to := reftest.Profile(c.to)
			b.SetBytes(int64(4 * len(m.Pix)))
			for b.Loop() {
				apply(b, m, Options{}, to)
			}
		})
	}
}

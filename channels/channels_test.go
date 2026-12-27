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

package channels

import (
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// kinds returns images with different channels.
func kinds(t testing.TB) map[string]*raster.Image {
	images := reftest.Kinds(t, 13, 9)
	images["cmyk"] = reftest.Noise(t, 13, 9, raster.CMYK)
	images["cmyk alpha"] = reftest.Noise(t, 13, 9, raster.CMYK, raster.Alpha)
	images["linear"] = reftest.Noise(t, 13, 9, raster.RGB)
	return images
}

// TestSeparate compares [Separate] with the C program.
func TestSeparate(t *testing.T) {
	magick := reftest.Find(t)
	for name, m := range kinds(t) {
		for _, text := range []string{"default", "GA", "B", "K", "RGB"} {
			t.Run(name+"/"+text, func(t *testing.T) {
				t.Parallel()
				selection, _ := raster.ParseSelection(text)
				got, err := Separate(m, selection)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, magick.Apply(t, m, "-channel", text, "-separate"), 0)
			})
		}
	}
}

// TestCombine compares [Combine] with the C program, for images with the same size and with different sizes.
func TestCombine(t *testing.T) {
	magick := reftest.Find(t)
	small, color := reftest.Noise(t, 5, 4, raster.GRAY), reftest.Noise(t, 13, 9, raster.SRGB)
	for name, m := range kinds(t) {
		list := []*raster.Image{m, small, color, m, small}
		for _, text := range []string{"", "sRGB", "RGB", "Gray", "LinearGray", "CMYK", "HSL", "Lab"} {
			for count := 1; count <= len(list); count++ {
				space, args := CombinedSpace(list[:count]), []string{"-combine"}
				if text != "" {
					space, _ = raster.ParseColorspace(text)
					args = []string{"+combine", text}
				}
				if space == raster.CMYK && m.Space != raster.CMYK && count < 4 {
					continue // The C program does not set the black channel here.
				}
				if count > len(space.Channels())+1 {
					continue // The C program puts the other images into channels that the port does not have.
				}
				t.Run(name+"/"+text+"/"+string(rune('0'+count)), func(t *testing.T) {
					t.Parallel()
					got, err := Combine(list[:count], space)
					if err != nil {
						t.Fatal(err)
					}
					if !space.IsSRGBCompatible() && space != raster.CMYK { // The C program would convert the samples when it writes them.
						args = append(args, "-set", "colorspace", "sRGB")
						if got, err = colors.Relabel(got, raster.SRGB, got.Channels()[3:]...); err != nil {
							t.Fatal(err)
						}
					}
					reftest.Same(t, []*raster.Image{got}, magick.ApplyList(t, list[:count], args...), 1e-7)
				})
			}
		}
	}
}

// TestMix compares [Mix] with the C program.
func TestMix(t *testing.T) {
	magick := reftest.Find(t)
	small := reftest.Noise(t, 5, 4, raster.SRGB, raster.Alpha)
	for name, m := range kinds(t) {
		for _, text := range []string{
			"red", "gray", "alpha", "red,green", "green,red", "blue, green, red", "red<=>blue", "red=>blue", "red=50%", "green=1000,blue",
			"red=>alpha", "red<=>alpha", "red;green;blue", "red ; green,", "red;", "red | alpha", "red, | blue=>green", "k=>r", "0,2,1", "|", "",
			"red=>green,red=>blue", "red=-5%", "4", "blue=50%;| alpha=>red", "RED , Magenta=>c",
		} {
			t.Run(name+"/"+text, func(t *testing.T) {
				t.Parallel()
				got, err := Mix([]*raster.Image{m, small}, text)
				if errors.Is(err, ErrMissing) || errors.Is(err, ErrUnknown) {
					t.Skip(err)
				}
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, magick.ApplyList(t, []*raster.Image{m, small}, "-channel-fx", text), 0)
			})
		}
	}
}

// TestErrors gives incorrect arguments to the functions.
func TestErrors(t *testing.T) {
	m := reftest.Noise(t, 3, 2, raster.SRGB)
	for text, want := range map[string]error{
		"zz": ErrUnknown, "red,,blue": ErrUnknown, "red>blue": ErrUnknown, "red=>": ErrUnknown, "red=>meta": errors.ErrUnsupported, "99": ErrUnknown,
		"alpha": ErrMissing, "k": ErrMissing, "index": ErrMissing, "-1": ErrUnknown, "nan": ErrUnknown, "red<=>50": ErrMissing,
	} {
		if _, err := Mix([]*raster.Image{m}, text); !errors.Is(err, want) {
			t.Errorf("%q gives %v", text, err)
		}
	}
	if _, err := Mix(nil, "red"); !errors.Is(err, ErrNoImages) {
		t.Error(err)
	}
	if _, err := Combine(nil, raster.SRGB); !errors.Is(err, ErrNoImages) {
		t.Error(err)
	}
}

// TestPalette separates and exchanges the channels of an image with a palette.
func TestPalette(t *testing.T) {
	m, err := colors.Reduce(reftest.Noise(t, 9, 9, raster.SRGB), colors.ReduceOptions{Colors: 5})
	if err != nil {
		t.Fatal(err)
	}
	parts, err := Separate(m, 0)
	if err != nil || len(parts) != 3 || parts[1].Has(raster.Index) || parts[1].Pix[4] != m.ColorAt(4, 0).Green {
		t.Errorf("%d images, %v", len(parts), err)
	}
	mixed, err := Mix([]*raster.Image{m}, "blue,green,red")
	if err != nil || mixed[0].Has(raster.Index) || mixed[0].ColorAt(3, 3).Red != m.ColorAt(3, 3).Blue {
		t.Error(err)
	}
}

// BenchmarkChannels measures the functions of the package with a color image.
func BenchmarkChannels(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	parts, err := Separate(m, 0)
	if err != nil {
		b.Fatal(err)
	}
	for name, work := range map[string]func() error{
		"separate": func() error { _, err := Separate(m, 0); return err },
		"combine":  func() error { _, err := Combine(parts, raster.SRGB); return err },
		"exchange": func() error { _, err := Mix([]*raster.Image{m}, "red<=>blue"); return err },
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := work(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

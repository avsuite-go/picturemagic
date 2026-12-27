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

package pattern

import (
	"errors"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestReference compares all patterns with those of the C program, with and without a size.
func TestReference(t *testing.T) {
	program := reftest.Find(t)
	for line := range strings.Lines(patterns) {
		name, _, _ := strings.Cut(line, " ")
		for _, size := range []string{"", "50x37"} {
			o := &format.DecodeOptions{}
			args := []string{"pattern:" + name, "-depth", "64", "-define", "quantum:format=floating-point", "miff:-"}
			if size != "" {
				o.Defines.Set("size", size)
				args = append([]string{"-size", size}, args...)
			}
			images, err := format.Find("PATTERN").Make(name, o)
			if err != nil {
				t.Fatal(err)
			}
			images[0].Depth = 32 // The C program gives this depth for the file with 64 bits.
			want := program.Read(t, program.Run(t, nil, args...), "miff")
			reftest.SamePixels(t, images[0], want[0], 0)
			if t.Failed() {
				t.Fatalf("pattern %s, size %q", name, size)
			}
		}
	}
}

// TestErrors examines arguments that are not correct.
func TestErrors(t *testing.T) {
	broken := errors.New("broken")
	for _, test := range []struct {
		format, text, size string
		open               func(string) ([]*raster.Image, error)
		want               error
	}{
		{"PATTERN", "zork", "", nil, ErrUnknown},
		{"PATTERN", "bricks", "11x1", nil, format.ErrLimit},
		{"TILE", "a.png", "", nil, ErrSize},
		{"TILE", "", "3x3", nil, ErrName},
		{"TILE", "TILE:a.png", "3x3", nil, ErrNested},
		{"TILE", "a.png", "3x3", nil, format.ErrUnsupported},
		{"TILE", "a.png", "3x3", func(string) ([]*raster.Image, error) { return nil, broken }, broken},
		{"TILE", "a.png", "3x3", func(string) ([]*raster.Image, error) { return nil, nil }, ErrName},
	} {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 10}, Open: test.open}
		if test.size != "" {
			o.Defines.Set("size", test.size)
		}
		if test.format == "PATTERN" {
			o.Limits.Width = 16
			o.Defines.Set("size", strings.Replace(test.size, "11x1", "17x1", 1))
		}
		if _, err := format.Find(test.format).Make(test.text, o); !errors.Is(err, test.want) {
			t.Errorf("%s:%s: the error is %v", test.format, test.text, err)
		}
	}
}

// Benchmark measures one million pixels.
func Benchmark(b *testing.B) {
	o := &format.DecodeOptions{Open: func(string) ([]*raster.Image, error) {
		m, err := raster.New(100, 100, raster.SRGB)
		return []*raster.Image{m}, err
	}}
	o.Defines.Set("size", "1000x1000")
	for _, name := range []string{"PATTERN", "TILE"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Find(name).Make("bricks", o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

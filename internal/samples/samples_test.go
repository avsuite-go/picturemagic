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

package samples_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// layouts returns the layouts for all depths.
func layouts() []samples.Layout {
	var list []samples.Layout
	for _, little := range []bool{false, true} {
		for depth := 1; depth <= 64; depth++ {
			list = append(list, samples.Layout{Depth: depth, LittleEndian: little})
		}
		for _, depth := range []int{16, 24, 32, 64} {
			list = append(list, samples.Layout{Depth: depth, LittleEndian: little, Float: true, Scale: raster.Max})
		}
	}
	return list
}

// row returns samples from no intensity to full intensity.
func row(count int) []float32 {
	values := make([]float32, count)
	for i := range values {
		values[i] = float32(i) * raster.Max / float32(count-1)
	}
	return values
}

// TestRoundTrip makes sure that each layout reads the samples that it wrote.
func TestRoundTrip(t *testing.T) {
	want := row(13)
	for _, l := range layouts() {
		data, got := make([]byte, l.RowSize(len(want))), make([]float32, len(want))
		l.Packer()(data, want)
		l.Unpacker()(got, data)
		tolerance := raster.Max/math.Exp2(float64(l.Depth)) + 0.01
		if l.Float && l.Depth == 16 {
			tolerance = 32
		} else if l.Float {
			tolerance = 1
		}
		for i := range want {
			if math.Abs(float64(got[i])-float64(want[i])) > tolerance {
				t.Errorf("%+v: the sample %d is %v and not %v", l, i, got[i], want[i])
			}
		}
	}
}

// TestNotNumber makes sure that a value that is not a number becomes 0.
func TestNotNumber(t *testing.T) {
	for _, l := range layouts() {
		if !l.Float {
			continue
		}
		data := make([]byte, l.Depth/8)
		for i := range data {
			data[i] = 0xff
		}
		got := []float32{1}
		if l.Unpacker()(got, data); got[0] != 0 {
			t.Errorf("%+v: the sample is %v", l, got[0])
		}
	}
}

// BenchmarkLayouts measures one row of 1920 pixels with three samples.
func BenchmarkLayouts(b *testing.B) {
	values := row(1920 * 3)
	for _, l := range []samples.Layout{{Depth: 1}, {Depth: 8}, {Depth: 10}, {Depth: 16}, {Depth: 64}, {Depth: 32, Float: true, Scale: raster.Max}} {
		data := make([]byte, l.RowSize(len(values)))
		pack, unpack := l.Packer(), l.Unpacker()
		b.Run(fmt.Sprintf("Pack %d %v", l.Depth, l.Float), func(b *testing.B) {
			for b.Loop() {
				pack(data, values)
			}
		})
		b.Run(fmt.Sprintf("Unpack %d %v", l.Depth, l.Float), func(b *testing.B) {
			for b.Loop() {
				unpack(values, data)
			}
		})
	}
}

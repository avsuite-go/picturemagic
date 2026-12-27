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

package fl32_test

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/fl32"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file returns a file with 3×2 pixels.
//
// Parameters:
//   - channels: the number of samples of a pixel.
//   - values: the first samples. The others go from 0 to 1.
func file(channels int, values ...float64) []byte {
	data := []byte("FL32\x02\x00\x00\x00\x03\x00\x00\x00")
	data = binary.LittleEndian.AppendUint32(data, uint32(channels))
	for i := range 6 * channels {
		v := float64(i) / float64(6*channels)
		if i < len(values) {
			v = values[i]
		}
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(float32(v)))
	}
	return data
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "gray", Format: "FL32", Data: file(1)},
		{Name: "gray with alpha", Format: "FL32", Data: file(2)},
		{Name: "color", Format: "FL32", Data: file(3)},
		{Name: "color with alpha", Format: "FL32", Data: file(4)},
		{Name: "special numbers", Format: "FL32", Data: file(3, -1, 7e9, 1e-40, math.Inf(1), math.NaN(), math.Inf(-1), 1e34)},
		{Name: "more bytes", Format: "FL32", Data: slices.Concat(file(1), make([]byte, 5))},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "FL32"},
		{Name: "mark", Format: "FL32", Data: slices.Concat([]byte("fl32"), file(1)[4:])},
		{Name: "no width", Format: "FL32", Data: []byte("FL32\x02\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00abcd")},
		{Name: "no channels", Format: "FL32", Data: file(0)},
		{Name: "many channels", Format: "FL32", Data: file(64)},
		{Name: "short", Format: "FL32", Data: file(3)[:80]},
		{Name: "large", Format: "FL32", Data: []byte("FL32\xff\xff\xff\xff\xff\xff\xff\xff\x01\x00\x00\x00abcd")},
	},
	Writers: []string{"FL32"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionUnknown, "quantum:minimum", "1", "quantum:maximum", "3")},
}

// TestChannels makes sure that the reader does not ignore the channels that the port does not have.
func TestChannels(t *testing.T) {
	if _, err := format.Find("FL32").Read(file(5), nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error is %v", err)
	}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

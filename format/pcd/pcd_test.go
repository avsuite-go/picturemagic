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

package pcd_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	_ "github.com/avsuite-go/picturemagic/format/pcd"  // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	sector      = 0x800
	turn        = 0xe02        // The position of the orientation.
	differences = 388 * sector // The position of the differences for 1536x1024 pixels.
)

// codes is a Huffman table: the bits as a text for each difference.
var codes = []struct {
	change int
	bits   string
}{{0, "0"}, {1, "100"}, {-1, "101"}, {40, "1100"}, {-40, "1101"}, {90, "1110"}}

// bitWriter collects bits.
type bitWriter struct {
	data []byte
	free int // The number of bits of the last byte that are not used.
}

// add adds bits from a text with the characters 0 and 1.
func (w *bitWriter) add(bits string) {
	for _, c := range bits {
		if w.free == 0 {
			w.data, w.free = append(w.data, 0), 8
		}
		w.free--
		w.data[len(w.data)-1] |= byte(c-'0') << w.free
	}
}

// addDifferences adds tables and differences to a file. Only some rows have differences.
//
// Parameters:
//   - file: the file.
//   - tables: the number of tables.
//   - width, height: the size of the image.
//   - color: also adds differences for the colors.
func addDifferences(file []byte, tables, width, height int, color bool) []byte {
	for range tables {
		file = append(file, byte(len(codes)-1))
		for _, c := range codes {
			value := 0
			for i, b := range c.bits {
				value |= int(b-'0') << (15 - i)
			}
			file = append(file, byte(len(c.bits)-1), byte(value>>8), byte(value), byte(c.change))
		}
	}
	w := &bitWriter{data: append(file, make([]byte, sector-len(file)%sector)...)}
	r := rand.New(rand.NewPCG(uint64(width), 1))
	start := func(component, row int) {
		w.add(fmt.Sprintf("%024b%02b%013b0", 0xfffffe, component, row))
	}
	for i := range 40 {
		component, count := 0, width
		if color && i%2 != 0 {
			component, count = 2+i/2%2, width/2
		}
		start(component, i*height/40)
		for range count {
			w.add(codes[r.IntN(len(codes))].bits)
		}
	}
	start(0, height)
	return append(w.data, make([]byte, 2*sector-len(w.data)%sector)...)
}

// photo makes a file with all sizes.
func photo() []byte {
	r := rand.New(rand.NewPCG(1, 2))
	file := make([]byte, differences)
	for i := range file[4*sector:] {
		if i%7 == 0 {
			file[4*sector+i] = byte(r.Uint32())
		}
	}
	copy(file[sector:], "PCD_IPI")
	file = addDifferences(file, 1, 1536, 1024, false)
	return file
}

// large makes a file whose differences for 1536x1024 pixels have three tables, because ImageMagick reads this number of tables when it
// reads the size with 3072x2048 pixels.
func large() []byte {
	file := addDifferences(photo()[:differences], 3, 1536, 1024, false)
	// The reader has the next 32 bits in advance, thus it can use the first bytes of one more sector.
	return addDifferences(append(file[:len(file)-sector], make([]byte, 12*sector)...), 3, 3072, 2048, true)
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	file := photo()
	for _, name := range []string{"PCD", "PCDS"} {
		for _, size := range []string{"100x100", "192x128", "193x20", "384x256", "700x500", "1000x20", "1536x1024"} {
			t.Run(name+" "+size, func(t *testing.T) {
				if filetest.SameReader(t, program, file, name, "size", size) == nil {
					t.Error("there is no image")
				}
			})
		}
	}
	for i := range byte(4) {
		t.Run(fmt.Sprint("orientation ", i), func(t *testing.T) {
			turned := bytes.Clone(file)
			turned[turn] = i
			if filetest.SameReader(t, program, turned, "PCD") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// TestLarge compares the reader for a large size with the C program.
func TestLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("the images are large")
	}
	program := reftest.Find(t)
	if filetest.SameReader(t, program, large(), "PCD", "size", "3072x2048") == nil {
		t.Error("there is no image")
	}
	// ImageMagick has an error for the largest size, because it calculates an incorrect limit for its memory.
	images, err := format.Decode(large(), "PCD", &format.DecodeOptions{Scenes: "6"})
	if err != nil || images[0].Width() != 6144 {
		t.Errorf("the largest size is not correct: %v", err)
	}
}

// TestScenes makes sure that the number after the name of a file selects the size.
func TestScenes(t *testing.T) {
	file := photo()
	for scenes, width := range map[string]int{"": 768, "0": 192, "1": 192, "2": 384, "3-5": 768, "4": 1536} {
		images, err := format.Decode(file, "PCD", &format.DecodeOptions{Scenes: scenes})
		if err != nil {
			t.Fatal(err)
		}
		if got := images[0].Width(); got != width {
			t.Errorf("the scene %q has %d columns, not %d", scenes, got, width)
		}
	}
}

// TestOverview makes sure that the reader finds all images of an overview file.
func TestOverview(t *testing.T) {
	const size = 192 * 128 * 3 / 2
	file := make([]byte, 5*sector+3*size)
	copy(file, "PCD_OPA")
	binary.BigEndian.PutUint16(file[10:], 3)
	file[5*sector+2*size] = 200
	images, err := format.Decode(file, "PCD", nil)
	if err != nil || len(images) != 3 {
		t.Fatalf("there are %d images, and the error is %v", len(images), err)
	}
	if got := images[2].Pix[0]; got != raster.From8(200) {
		t.Errorf("the first sample is %g", got)
	}
	if _, err := format.Decode(file[:len(file)-1], "PCD", nil); err == nil {
		t.Error("a short file has no error")
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	file := photo()
	for i := range uint64(40) {
		r := rand.New(rand.NewPCG(i, 1))
		bad := bytes.Clone(file)
		if i%4 == 0 {
			bad = bad[:r.IntN(len(bad))]
		} else if i%4 < 3 {
			bad[differences+r.IntN(1+4*len(codes))] = byte(r.Uint32())
		} else {
			bad[(differences+len(bad))/2] = 0xff
		}
		t.Run(fmt.Sprint(i), func(t *testing.T) { filetest.SameReader(t, program, bad, "PCD", "size", "1536x1024") })
	}
}

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range map[string]*raster.Image{
		"color": reftest.Noise(t, 90, 50, raster.SRGB), "portrait": reftest.Noise(t, 41, 90, raster.SRGB), "gray": reftest.Noise(t, 90, 50, raster.GRAY),
		"alpha": reftest.Noise(t, 90, 50, raster.SRGB, raster.Alpha), "CMYK": reftest.Noise(t, 90, 50, raster.CMYK),
		"large": reftest.Noise(t, 1000, 300, raster.SRGB), "full": reftest.Noise(t, 768, 512, raster.SRGB),
	} {
		t.Run(name, func(t *testing.T) {
			var file bytes.Buffer
			if err := format.Encode(&file, []*raster.Image{m}, "MIFF", nil); err != nil {
				t.Fatal(err)
			}
			filetest.SameWriter(t, program, file.Bytes(), "MIFF", "PCD", format.EncodeOptions{})
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	file := photo()
	for _, scene := range []string{"3", "4"} {
		b.Run(scene, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Decode(file, "PCD", &format.DecodeOptions{Scenes: scene}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// FuzzDecode makes sure that no file stops the program. The parameter has only the differences, because the file is large.
func FuzzDecode(f *testing.F) {
	file := photo()
	f.Add(file[differences:])
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 2000, Height: 2000, Memory: 1 << 26}, Scenes: "4"}
		format.Decode(append(bytes.Clone(file[:differences]), data...), "PCD", o)
	})
}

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

package dds_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/dds"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file makes a file with random blocks.
//
// Parameters:
//   - width, height: the size.
//   - flags, code, bits: the values for the pixels in the header.
//   - masks: the masks of the components.
//   - caps, caps2, mipmaps, depth: the other values of the header.
//   - extension: the header for the code "DX10", or nil.
//   - size: the number of bytes for the pixels.
func file(width, height int, flags uint32, code string, bits uint32, masks [4]uint32, caps, caps2, mipmaps, depth uint32, extension []uint32, size int) []byte {
	le := binary.LittleEndian
	data := []byte("DDS ")
	for _, v := range []uint32{124, 0x1007, uint32(height), uint32(width), 0, depth, mipmaps} {
		data = le.AppendUint32(data, v)
	}
	data = append(data, make([]byte, 44)...)
	data = le.AppendUint32(le.AppendUint32(data, 32), flags)
	data = append(append(data, code...), make([]byte, 4-len(code))...)
	for _, v := range slices.Concat([]uint32{bits}, masks[:], []uint32{caps, caps2, 0, 0, 0}, extension) {
		data = le.AppendUint32(data, v)
	}
	r := rand.New(rand.NewPCG(uint64(size), uint64(flags)))
	for i := range size {
		v := byte(r.Uint32())
		if i%16 == 0 && r.IntN(8) != 0 { // All modes of the method BC7 have the same probability.
			v = 1 << r.IntN(8)
		}
		data = append(data, v)
	}
	return data
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	read := func(name string, data []byte, defines ...string) {
		t.Helper()
		o, args := &format.DecodeOptions{}, []string(nil)
		for i := 0; i < len(defines); i += 2 {
			o.Defines.Set(defines[i], defines[i+1])
			args = append(args, "-define", defines[i]+"="+defines[i+1])
		}
		images, err := format.Decode(data, "DDS", o)
		out, _ := program.Try(data, append(args, "DDS:-", "-format", "x", "info:")...)
		if err != nil || len(out) == 0 {
			if (err == nil) != (len(out) > 0) {
				t.Errorf("%s: the error is %v, but the C program has %d images", name, err, len(out))
			}
			return
		}
		t.Run(name, func(t *testing.T) { reftest.Same(t, images, program.Read(t, data, "DDS", args...), 0) })
	}
	none := [4]uint32{}
	for _, size := range [][2]int{{1, 1}, {7, 5}, {32, 24}, {64, 64}} {
		w, h := size[0], size[1]
		const enough = 40000
		for _, code := range []string{"DXT1", "DXT3", "DXT5", "ATI2", "BC5U", "DXT2"} {
			read(fmt.Sprint(code, size), file(w, h, 4, code, 0, none, 0x1000, 0, 0, 0, nil, enough))
			read(fmt.Sprint(code, size, "copies"), file(w, h, 4, code, 0, none, 0x401000, 0, 4, 0, nil, enough), "dds:skip-mipmaps", "false")
		}
		for _, method := range []uint32{24, 28, 29, 61, 71, 72, 74, 75, 77, 78, 83, 85, 86, 87, 88, 91, 93, 98, 99, 100} {
			extension := []uint32{method, 3, 0, 1, 0}
			read(fmt.Sprint("DX10 ", method, size), file(w, h, 4, "DX10", 0, none, 0x401000, 0, 3, 0, extension, enough), "dds:skip-mipmaps", "no")
		}
		for i, c := range []struct {
			flags, bits uint32
			masks       [4]uint32
		}{
			{0x40, 24, [4]uint32{0xff0000, 0xff00, 0xff}}, {0x40, 24, [4]uint32{0xff, 0xff00, 0xff0000}}, {0x40, 32, [4]uint32{0xff0000, 0xff00, 0xff}},
			{0x40, 16, [4]uint32{0xf800, 0x7e0, 0x1f}}, {0x40, 16, [4]uint32{0x7c00, 0x3e0, 0x1f}}, {0x41, 16, [4]uint32{0x7c00, 0x3e0, 0x1f, 0x8000}},
			{0x41, 16, [4]uint32{0xf00, 0xf0, 0xf, 0xf000}}, {0x41, 16, none}, {0x41, 32, [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}},
			{0x41, 32, [4]uint32{0xff, 0xff00, 0xff0000, 0xff000000}}, {0x20000, 8, [4]uint32{0xff}}, {0x20001, 16, [4]uint32{0xff, 0, 0, 0xff00}},
			{0x20001, 16, [4]uint32{0xff, 0xff, 0xff, 0xff00}}, {2, 8, [4]uint32{0, 0, 0, 0xff}}, {2, 16, none}, {0, 24, none},
		} {
			for _, skip := range []string{"true", "false"} {
				if c.flags == 2 && skip == "false" {
					continue // The C program does not set the colors of the smaller copies.
				}
				read(fmt.Sprint("plain ", i, size, skip), file(w, h, c.flags, "", c.bits, c.masks, 0x401000, 0, 9, 0, nil, enough), "dds:skip-mipmaps", skip)
			}
		}
	}
	read("cube", file(16, 16, 4, "DXT1", 0, none, 0x401000, 0x3e00, 3, 0, nil, 4000))
	read("cube with copies", file(16, 16, 4, "DXT1", 0, none, 0x400000, 0x3e00, 3, 0, nil, 4000), "dds:skip-mipmaps", "false")
	read("cube without sides", file(16, 16, 4, "DXT1", 0, none, 0x401000, 0x200, 3, 0, nil, 4000))
	read("volume", file(16, 8, 4, "DXT5", 0, none, 0x401000, 0x200000, 3, 4, nil, 4000), "dds:skip-mipmaps", "false")
	read("short", file(16, 16, 4, "DXT1", 0, none, 0x1000, 0, 0, 0, nil, 127))
	read("short cube", file(16, 16, 4, "DXT3", 0, none, 0x1000, 0x3e00, 0, 0, nil, 600))
	read("short header", file(16, 16, 4, "DX10", 0, none, 0x1000, 0x3e00, 0, 0, nil, 11))
	read("empty", file(0, 16, 4, "DXT1", 0, none, 0x1000, 0, 0, 0, nil, 127))
}

// software is the position of the name of the program in the header, and softwareEnd is its end.
const software, softwareEnd = 32, 76

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	images := reftest.Kinds(t, 32, 16)
	for name, m := range reftest.Kinds(t, 13, 7) {
		images[name+" small"] = m
	}
	smooth, err := raster.New(64, 48, raster.SRGB, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	for y := range 48 {
		for x := range 64 {
			copy(smooth.Row(y)[4*x:], []float32{raster.From8(uint8(4*x + y%3)), raster.From8(uint8(y / 8 * 40)), raster.From8(uint8(x/4*8 + y)),
				raster.From8(uint8(max(0, 6*x-100)))})
		}
	}
	images["smooth"] = smooth
	for name, m := range images {
		for _, settings := range [][]string{
			nil, {"dds:compression", "dxt1"}, {"dds:compression", "dxt5"}, {"dds:compression", "none"}, {"dds:cluster-fit", "true"},
			{"dds:cluster-fit", "true", "dds:weight-by-alpha", "true"}, {"dds:mipmaps", "2"}, {"dds:mipmaps", "0"}, {"dds:raw", "true"},
			{"dds:fast-mipmaps", "true", "dds:compression", "none"},
		} {
			for _, as := range []string{"DDS", "DXT1", "DXT5"} {
				o, args := &format.EncodeOptions{}, []string(nil)
				for i := 0; i < len(settings); i += 2 {
					o.Defines.Set(settings[i], settings[i+1])
					args = append(args, "-define", settings[i]+"="+settings[i+1])
				}
				var out bytes.Buffer
				if err := format.Encode(&out, []*raster.Image{m}, as, o); err != nil {
					t.Fatal(err)
				}
				want, err := program.TryEncode(m, as, args...)
				if err != nil {
					t.Fatal(err)
				}
				got := out.Bytes()
				if len(got) == len(want) && !slices.Contains(settings, "dds:raw") {
					copy(got[software:softwareEnd], want[software:softwareEnd])
				}
				if !bytes.Equal(got, want) {
					n := 0
					for n < min(len(got), len(want)) && got[n] == want[n] {
						n++
					}
					t.Errorf("%s as %s, %v: the files are different at the byte %d of %d and %d", name, as, settings, n, len(got), len(want))
				}
			}
		}
	}
}

// TestList writes smaller copies from a list.
func TestList(t *testing.T) {
	program := reftest.Find(t)
	list := []*raster.Image{reftest.Noise(t, 12, 9, raster.SRGB), reftest.Noise(t, 6, 4, raster.SRGB), reftest.Noise(t, 3, 2, raster.SRGB)}
	o := &format.EncodeOptions{}
	o.Defines.Set("dds:mipmaps", "fromlist")
	var out bytes.Buffer
	if err := format.Encode(&out, list, "DDS", o); err != nil {
		t.Fatal(err)
	}
	want, err := program.TryEncodeList(list, "DDS", "-define", "dds:mipmaps=fromlist")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes()[softwareEnd:], want[softwareEnd:]) {
		t.Error("the files are different")
	}
	if err := format.Encode(&out, list[1:2:2], "DDS", o); err != nil {
		t.Error(err)
	}
	if err := format.Encode(&out, []*raster.Image{list[0], list[2]}, "DDS", o); err == nil {
		t.Error("a copy with an incorrect size gives no error")
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	none := [4]uint32{}
	f.Add(file(9, 7, 4, "DXT1", 0, none, 0x401000, 0x3e00, 3, 0, nil, 200))
	f.Add(file(9, 7, 4, "DX10", 0, none, 0x401000, 0, 3, 0, []uint32{98, 3, 0, 1, 0}, 200))
	f.Add(file(9, 7, 0x41, "", 16, [4]uint32{0x7c00, 0x3e0, 0x1f, 0x8000}, 0x401000, 0, 3, 0, nil, 200))
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000}}
		o.Defines.Set("dds:skip-mipmaps", "false")
		format.Decode(data, "DDS", o)
	})
}

// BenchmarkDDS measures the reader and the writer.
func BenchmarkDDS(b *testing.B) {
	m := reftest.Noise(b, 1024, 1024, raster.SRGB, raster.Alpha)
	for _, setting := range []string{"dds:compression=none", "dds:compression=dxt1", "dds:compression=dxt5", "dds:cluster-fit=true"} {
		o := &format.EncodeOptions{}
		o.Defines.Set("dds:mipmaps", "0")
		name, value, _ := bytes.Cut([]byte(setting), []byte("="))
		o.Defines.Set(string(name), string(value))
		var out bytes.Buffer
		b.Run("Encode/"+setting, func(b *testing.B) {
			for b.Loop() {
				out.Reset()
				if err := format.Encode(&out, []*raster.Image{m}, "DDS", o); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("Decode/"+setting, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Decode(out.Bytes(), "DDS", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	data := file(1024, 1024, 4, "DX10", 0, [4]uint32{}, 0x1000, 0, 0, 0, []uint32{98, 3, 0, 1, 0}, 1<<20)
	b.Run("Decode/BC7", func(b *testing.B) {
		for b.Loop() {
			if _, err := format.Decode(data, "DDS", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

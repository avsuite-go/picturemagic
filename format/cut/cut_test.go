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

package cut_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/cut" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
)

const headerSize = 60 // The bytes that the test for damaged files changes.

// file makes a file. Each row has runs of equal bytes, and bytes without a pattern.
//
// Parameters:
//   - width, height: the size in pixels.
//   - stride: the number of bytes of a row.
//   - highest: the highest value of a byte.
func file(width, height, stride, highest int) []byte {
	r := rand.New(rand.NewPCG(uint64(width), uint64(stride)))
	order := binary.LittleEndian
	var data []byte
	for _, v := range []int{width, height, 0} {
		data = order.AppendUint16(data, uint16(v))
	}
	for range height {
		var line []byte
		for left, i := stride, 0; left > 0; i++ {
			n := min(left, 1+r.IntN(127))
			left -= n
			if i%2 == 0 {
				line = append(line, byte(0x80|n), byte(r.IntN(highest+1)))
				continue
			}
			line = append(line, byte(n))
			for range n {
				line = append(line, byte(r.IntN(highest+1)))
			}
		}
		data = append(append(order.AppendUint16(data, uint16(len(line)+1)), line...), 0)
	}
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	return map[string][]byte{
		"8 bits": file(300, 11, 300, 255), "4 bits": file(300, 11, 150, 255), "1 bit": file(400, 11, 50, 255), "black and white": file(300, 11, 300, 1),
		"15 colors": file(300, 11, 300, 15),
	}
}

// palette makes the file of a palette.
//
// Parameters:
//   - count: the number of colors.
//   - limits: the highest value of each component.
func palette(count int, limits ...int) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	order := binary.LittleEndian
	data := append([]byte("AH"), 0xe3, 0, 0, 2, 10, 0, 0, 0, 0, 0)
	data = order.AppendUint16(data, uint16(count-1))
	for _, v := range limits {
		data = order.AppendUint16(data, uint16(v))
	}
	data = append(data, make([]byte, 20)...)
	for range count {
		if len(data)%512 > 506 {
			data = append(data, make([]byte, 512-len(data)%512)...)
		}
		for _, limit := range limits {
			data = order.AppendUint16(data, uint16(r.IntN(max(limit, 1)+1)))
		}
	}
	return data
}

// TestPalette compares files with a palette with the C program.
func TestPalette(t *testing.T) {
	program := reftest.Find(t)
	for name, test := range map[string]struct {
		name string
		data []byte
	}{
		"small limits":    {"image.pal", palette(256, 63, 63, 31)},
		"large limits":    {"image.PAL", palette(256, 65535, 0, 255)},
		"few colors":      {"image.PAL", palette(20, 255, 255, 255)},
		"no extension":    {"image", palette(256, 255, 255, 255)},
		"one color":       {"image.PAL", palette(1, 255, 255, 255)},
		"other signature": {"image.PAL", make([]byte, 2000)},
		"short":           {"image.PAL", palette(256, 63, 63, 63)[:1000]},
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			data := files(t)["15 colors"]
			if name != "few colors" {
				data = files(t)["8 bits"]
			}
			for name, data := range map[string][]byte{"image.cut": data, test.name: test.data} {
				if err := os.WriteFile(filepath.Join(directory, name), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			images, err := format.Decode(data, "CUT", &format.DecodeOptions{Beside: func(extension string) ([]byte, error) {
				data, err := os.ReadFile(filepath.Join(directory, "image"+extension))
				if os.IsNotExist(err) {
					return nil, nil
				}
				return data, err
			}})
			path := "CUT:" + filepath.Join(directory, "image.cut")
			_, failure := program.Try(nil, path, "null:")
			if damaged := name == "short"; (err != nil) != damaged || (failure != nil) != damaged {
				t.Errorf("the error is %v, and the C program has %v", err, failure)
			}
			if err == nil && failure == nil {
				reftest.Same(t, images, program.ReadFile(t, path), 0)
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	data := file(1024, 1024, 1024, 255)
	b.SetBytes(1 << 20)
	for b.Loop() {
		if _, err := format.Decode(data, "CUT", nil); err != nil {
			b.Fatal(err)
		}
	}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "CUT") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		for i := range uint64(25) {
			r := rand.New(rand.NewPCG(i, uint64(len(data))))
			bad := bytes.Clone(data[:len(data)-int(i%5*i)])
			for range i % 4 {
				bad[r.IntN(min(len(bad), headerSize))] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "CUT") })
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, data := range files(f) {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "CUT", o)
	})
}

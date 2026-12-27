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

package lerc

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// loads has the names of the synthetic data: a smooth wave, noise, few different values, wide ranges, and equal values.
var loads = []string{"waves", "noise", "areas", "range", "equal"}

// synthetic returns an image. The same parameters always give the same image, because the files in testdata have these images too.
//
// Parameters:
//   - load: a name from [loads].
//   - t: the type of the samples.
//   - width, height, depth: the size.
//   - masked: tells that a part of the pixels has no value.
func synthetic(load string, t Type, width, height, depth int, masked bool) *Image {
	m := &Image{Type: t, Width: width, Height: height, Depth: depth}
	state := uint32(1)
	random := func(n uint32) float64 {
		state = state*1664525 + 1013904223
		return float64(state >> 8 % n)
	}
	area := 0.0
	for i := range width * height * depth {
		x, y, z := i/depth%width, i/depth/width, i%depth
		v := 7.0
		switch load {
		case "waves":
			v = math.Floor(60+40*math.Sin(float64(x+9*z)/11)*math.Cos(float64(y)/7)) + random(3)
		case "noise":
			v = random(128)
		case "areas":
			if random(20) == 0 {
				area = random(5) * 25
			}
			v = area
		case "range":
			if t.Size() > 1 {
				v = random(32768)
			}
			if t.Size() > 2 {
				v *= 65000
			}
		}
		if t >= Float32 {
			v += 0.25
		}
		b, _ := convert(t, v)
		m.Pix = append(m.Pix, b...)
	}
	if masked {
		m.Valid = make([]bool, width*height)
		for k := range m.Valid {
			x, y := k%width-width/2, k/width-height/2
			m.Valid[k] = x*x+y*y < width*height/5
		}
	}
	return m
}

// check compares two images. It ignores the samples of pixels that have no value.
//
// Parameters:
//   - got, want: the images.
//   - limit: the maximum difference.
func check(t *testing.T, got, want *Image, limit float64) {
	t.Helper()
	size := want.Type.Size()
	for i := range len(want.Pix) / size {
		k := i / want.Depth
		valid := want.Valid == nil || want.Valid[k]
		if (got.Valid == nil || got.Valid[k]) != valid {
			t.Fatalf("pixel %d: the mask is wrong", k)
		}
		a, _ := readReduced(&reader{got.Pix[i*size:]}, got.Type, 0)
		b, _ := readReduced(&reader{want.Pix[i*size:]}, want.Type, 0)
		if valid && math.Abs(a-b) > limit {
			t.Fatalf("sample %d is %v, not %v", i, a, b)
		}
	}
}

// TestRoundTrip makes sure that the reader gets the image of the writer.
func TestRoundTrip(t *testing.T) {
	for _, load := range loads {
		for kind := Int8; kind <= Float64; kind++ {
			for _, size := range [][3]int{{1, 1, 1}, {37, 23, 1}, {40, 48, 3}} {
				for _, masked := range []bool{false, true} {
					t.Run(fmt.Sprint(load, " ", kind, size, masked), func(t *testing.T) {
						m := synthetic(load, kind, size[0], size[1], size[2], masked)
						data, err := Encode(m)
						if err != nil {
							t.Fatal(err)
						}
						got, err := Decode(data, m.Width, m.Height, m.Depth)
						if err != nil {
							t.Fatal(err)
						}
						check(t, got, m, 0)
					})
				}
			}
		}
	}
}

// TestNaN makes sure that a pixel with NaN has no value.
func TestNaN(t *testing.T) {
	m := synthetic("waves", Float32, 20, 10, 1, false)
	nan, _ := convert(Float32, math.NaN())
	copy(m.Pix[4*33:], nan)
	data, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(data, 20, 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	m.Valid = maskWithout(200, 33)
	check(t, got, m, 0)
}

// maskWithout returns a mask where one pixel has no value.
//
// Parameters:
//   - n: the number of pixels.
//   - k: the pixel.
func maskWithout(n, k int) []bool {
	mask := make([]bool, n)
	for i := range mask {
		mask[i] = i != k
	}
	return mask
}

// TestFiles reads files that the C++ library made. The name has the load, the type, the depth, the version, and the maximum error in
// thousandths. For version 4, the writer must give the same bytes.
func TestFiles(t *testing.T) {
	names, err := filepath.Glob("testdata/*.lerc")
	if err != nil || len(names) == 0 {
		t.Fatal("no files", err)
	}
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			var load string
			var kind Type
			var depth, version, limit int
			if _, err := fmt.Sscanf(filepath.Base(name), "%5s-%d-%d-v%d-%d.lerc", &load, &kind, &depth, &version, &limit); err != nil {
				t.Fatal(err)
			}
			want := synthetic(load, kind, 37, 23, depth, true)
			got, err := Decode(data, 37, 23, depth)
			if err != nil {
				t.Fatal(err)
			}
			check(t, got, want, float64(limit)/1000)
			if version != 4 {
				return
			}
			if again, err := Encode(want); err != nil || !bytes.Equal(again, data) {
				t.Errorf("the writer gives %d bytes and not the %d bytes of the C++ library (%v)", len(again), len(data), err)
			}
		})
	}
}

// TestErrors makes sure that damaged data give an error.
func TestErrors(t *testing.T) {
	data, err := Encode(synthetic("waves", Uint8, 37, 23, 1, true))
	if err != nil {
		t.Fatal(err)
	}
	for i := range data {
		damaged := bytes.Clone(data)
		damaged[i] ^= 0x10
		if _, err := Decode(damaged, 37, 23, 1); err == nil {
			t.Errorf("byte %d: there is no error", i)
		}
		if _, err := Decode(data[:i], 37, 23, 1); err == nil {
			t.Errorf("%d bytes: there is no error", i)
		}
	}
	if _, err := Decode(data, 23, 37, 1); !errors.Is(err, ErrCorrupt) {
		t.Error("the wrong size gives", err)
	}
}

// FuzzDecode makes sure that no data stop the program. The function corrects the size and the checksum.
func FuzzDecode(f *testing.F) {
	names, _ := filepath.Glob("testdata/*.lerc")
	for _, name := range names {
		if data, err := os.ReadFile(name); err == nil {
			f.Add(data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 100 && data[len(key)] >= 4 {
			data = finish(bytes.Clone(data))
		}
		_, _ = Decode(data, 37, 23, 3)
	})
}

// benchmark calls a function for each load, with an image of 1000×1000 pixels.
//
// Parameters:
//   - f: the function. Its parameter is the image.
func benchmark(b *testing.B, f func(b *testing.B, m *Image)) {
	for _, load := range loads {
		for _, kind := range []Type{Uint8, Uint16, Float32} {
			m := synthetic(load, kind, 1000, 1000, 1, false)
			b.Run(fmt.Sprintf("%s/%d", load, kind), func(b *testing.B) {
				b.SetBytes(int64(len(m.Pix)))
				f(b, m)
			})
		}
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	benchmark(b, func(b *testing.B, m *Image) {
		for b.Loop() {
			if _, err := Encode(m); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	benchmark(b, func(b *testing.B, m *Image) {
		data, err := Encode(m)
		if err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if _, err := Decode(data, m.Width, m.Height, m.Depth); err != nil {
				b.Fatal(err)
			}
		}
	})
}

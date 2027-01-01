// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

package codec

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
)

// unlimited accepts all sizes. It is a parameter for Decode.
func unlimited(int, int, int, int) error { return nil }

// paint returns a file with calculated samples.
//
// Parameters:
//   - width, height: the size.
//   - channels: the number of planes.
//   - most: the value of a sample with the full intensity.
//   - frames: the number of frames.
//   - sample: returns the sample of a plane, from the numbers of the frame and the plane, and from the position.
func paint(width, height, channels int, most int32, frames int, sample func(f, p, x, y int) int32) *Movie {
	m := &Movie{Width: width, Height: height, Max: most, Chunks: map[string][]byte{}}
	for f := range frames {
		frame := &Frame{Delay: 10 * f}
		for p := range channels {
			plane := make([]int32, 0, width*height)
			for y := range height {
				for x := range width {
					plane = append(plane, min(max(sample(f, p, x, y), 0), most))
				}
			}
			frame.Planes = append(frame.Planes, plane)
		}
		m.Frames = append(m.Frames, frame)
	}
	return m
}

// noise returns a number from 0 to 255 without a visible structure.
func noise(f, p, x, y int) int32 {
	v := uint32(x)*0x9e3779b1 ^ uint32(y)*0x85ebca77 ^ uint32(p)*0xc2b2ae3d ^ uint32(f)*0x27d4eb2f
	v = (v ^ v>>15) * 0x2c1b3c6d
	return int32((v ^ v>>13) >> 24)
}

// smooth returns the samples of a picture that is similar to a photo.
func smooth(f, p, x, y int) int32 {
	wave := math.Sin(float64(x+3*f)/9+float64(p)) * math.Cos(float64(y)/13)
	return int32(128+100*wave) + noise(f, p, x, y)/40
}

// movies returns files for all transforms.
func movies() map[string]*Movie {
	circle := func(f, p, x, y int) int32 { // It moves, and some frames are equal.
		dx, dy := x-20-3*(f%4), y-16
		if dx*dx+dy*dy < 100 {
			return int32(200 - 60*p + dx)
		}
		return int32(40*p + y)
	}
	alphaOf := func(color func(f, p, x, y int) int32) func(f, p, x, y int) int32 {
		return func(f, p, x, y int) int32 {
			if p == alpha {
				return int32(16*x - 60)
			}
			return color(f, p, x, y)
		}
	}
	list := map[string]*Movie{
		"gray":              paint(50, 40, 1, 255, 1, smooth),
		"color":             paint(70, 50, 3, 255, 1, smooth),
		"noise":             paint(30, 30, 3, 255, 1, noise),
		"transparent":       paint(40, 45, 4, 255, 1, alphaOf(smooth)),
		"16 bits":           paint(40, 30, 3, 65535, 1, func(f, p, x, y int) int32 { return smooth(f, p, x, y)*250 + noise(f, p, x, y) }),
		"16 bits, few":      paint(40, 30, 3, 65535, 1, func(f, p, x, y int) int32 { return smooth(f, p, x, y) * 257 }),
		"few gray":          paint(40, 30, 1, 255, 1, func(f, p, x, y int) int32 { return int32((x + y) % 5 * 50) }),
		"few colors":        paint(40, 30, 3, 255, 1, func(f, p, x, y int) int32 { return int32((x/7 + p + y/5) % 9 * 30) }),
		"few, transparent":  paint(40, 30, 4, 255, 1, func(f, p, x, y int) int32 { return int32((x/7 + p + y/5) % 9 * 30) }),
		"buckets":           paint(400, 300, 3, 255, 1, func(f, p, x, y int) int32 { return int32((x/14*(p+1) + y/14*3) % 73 * 3) }),
		"buckets and alpha": paint(400, 300, 4, 255, 1, alphaOf(func(f, p, x, y int) int32 { return int32((x/14*(p+1) + y/14*3) % 73 * 3) })),
		"black":             paint(20, 20, 3, 255, 1, func(f, p, x, y int) int32 { return 0 }),
		"clear":             paint(20, 20, 4, 255, 1, func(f, p, x, y int) int32 { return 0 }),
		"one pixel":         paint(1, 1, 3, 255, 1, noise),
		"one gray pixel":    paint(1, 1, 1, 255, 1, noise),
		"row":               paint(33, 1, 3, 255, 1, noise),
		"column":            paint(1, 33, 4, 255, 1, noise),
		"animation":         paint(60, 40, 3, 255, 9, circle),
		"clear animation":   paint(60, 40, 4, 255, 9, alphaOf(circle)),
		"gray animation":    paint(60, 40, 1, 255, 9, circle),
		"two frames":        paint(20, 21, 3, 255, 2, smooth),
	}
	turns := paint(48, 48, 3, 255, 12, func(f, p, x, y int) int32 { // Each part of the picture has the pixels of an earlier frame.
		return noise((f+x/16+y/16)%3, p, x, y)
	})
	list["turns"] = turns
	list["gray turns"] = paint(48, 48, 1, 255, 12, func(f, p, x, y int) int32 { return noise((f+x/16+y/16)%3, p, x, y) })
	list["metadata"] = paint(9, 9, 1, 255, 1, noise)
	list["metadata"].Chunks = map[string][]byte{"iCCP": make([]byte, 300), "eXif": {1}, "eXmp": {}}
	list["animation"].Repeats = 7
	return list
}

// copyOf returns a copy of the pixels, because the writer changes them.
func copyOf(m *Movie) *Movie {
	c := &Movie{Width: m.Width, Height: m.Height, Max: m.Max, Repeats: m.Repeats, Chunks: m.Chunks}
	for _, f := range m.Frames {
		frame := &Frame{Delay: f.Delay}
		for _, plane := range f.Planes {
			frame.Planes = append(frame.Planes, slices.Clone(plane))
		}
		c.Frames = append(c.Frames, frame)
	}
	return c
}

// difference returns the largest error of a sample. The colors of transparent pixels have no effect.
//
// Parameters:
//   - a, b: the files. They must have the same size and the same number of frames and planes.
func difference(t testing.TB, a, b *Movie) int32 {
	t.Helper()
	if a.Width != b.Width || a.Height != b.Height || a.Max != b.Max || len(a.Frames) != len(b.Frames) || a.channels() != b.channels() {
		t.Fatalf("got %d×%d, %d frames, %d planes", b.Width, b.Height, len(b.Frames), b.channels())
	}
	worst := int32(0)
	for i, f := range a.Frames {
		for p, plane := range f.Planes {
			for j, v := range plane {
				if p == alpha || len(f.Planes) <= alpha || f.Planes[alpha][j] > 0 {
					d := v - b.Frames[i].Planes[p][j]
					worst = max(worst, d, -d)
				}
			}
		}
	}
	return worst
}

// write returns a file.
//
// Parameters:
//   - m: the contents.
//   - o: the settings.
func write(t testing.TB, m *Movie, o Options) []byte {
	t.Helper()
	data, err := Encode(copyOf(m), &o)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestRoundTrip writes files and reads them again.
func TestRoundTrip(t *testing.T) {
	for name, m := range movies() {
		for _, o := range []Options{{}, {Interlaced: true}, {Loss: 2}, {Interlaced: true, Loss: 2}} {
			t.Run(fmt.Sprintf("%s, %+v", name, o), func(t *testing.T) {
				t.Parallel()
				data := write(t, m, o)
				got, err := Decode(data, 100, unlimited)
				if err != nil {
					t.Fatal(err)
				}
				// An error of 4 in the differences of the colors changes a color by less than 10.
				if d := difference(t, m, got); d > 5*int32(o.Loss) {
					t.Errorf("the largest error is %d", d)
				}
				for i, f := range got.Frames {
					if len(m.Frames) > 1 && f.Delay != 10*i {
						t.Errorf("frame %d has the delay %d", i, f.Delay)
					}
				}
				if got.Repeats != m.Repeats || len(got.Chunks) != len(m.Chunks) || len(got.Chunks["iCCP"]) != len(m.Chunks["iCCP"]) {
					t.Error("the metadata are different")
				}
			})
		}
	}
}

// TestSize makes sure that the trees and the transforms make a file smaller.
func TestSize(t *testing.T) {
	list := movies()
	for name, most := range map[string]int{
		"few colors": 200, "buckets": 11000, "animation": 1900, "turns": 22500, "black": 20, "color": 6200, "16 bits, few": 3400,
	} {
		if size := len(write(t, list[name], Options{})); size > most {
			t.Errorf("%s: %d bytes, want at most %d", name, size, most)
		}
	}
}

// TestPart reads only some of the pixels, or files that end too early. The reader must give an approximate picture.
func TestPart(t *testing.T) {
	list := movies()
	for _, name := range []string{"gray", "color", "transparent", "few colors", "animation", "one pixel"} {
		data := write(t, list[name], Options{Interlaced: true})
		for _, quality := range []int{0, 5, 30, 90} {
			got, err := Decode(data, quality, unlimited)
			if err != nil {
				t.Fatal(name, quality, err)
			}
			if d := mean(list[name], got); d > 60 {
				t.Errorf("%s, quality %d: the mean error is %f", name, quality, d)
			}
		}
		if len(data) > 100 {
			got, err := Decode(data[:len(data)*3/4], 100, unlimited)
			if err != nil {
				t.Fatal(name, err)
			}
			if d := mean(list[name], got); d > 30 {
				t.Errorf("%s, short: the mean error is %f", name, d)
			}
		}
	}
	data := write(t, list["color"], Options{})
	if _, err := Decode(data, 50, unlimited); err != nil {
		t.Error(err)
	}
	if _, err := Decode(data[:len(data)/2], 100, unlimited); !errors.Is(err, format.ErrCorrupt) {
		t.Errorf("short file: %v", err)
	}
}

// mean returns the mean error of the first plane that is not transparent.
func mean(a, b *Movie) float64 {
	sum, count := 0.0, 0
	for i, v := range a.Frames[0].Planes[0] {
		if a.channels() <= alpha || a.Frames[0].Planes[alpha][i] > 0 {
			sum, count = sum+math.Abs(float64(v-b.Frames[0].Planes[0][i])), count+1
		}
	}
	return sum / float64(count)
}

// permuteFor is the transform with a new order of the planes for the tests, because the writer does not use it.
func permuteFor(m *Movie, subtracts bool) *permute {
	t := &permute{subtracts: subtracts, order: []int32{1, 0, 2, 3}[:m.channels()]}
	m.change(func(planes [][]int32, i int) {
		planes[0][i], planes[1][i] = planes[1][i], planes[0][i]
		if subtracts {
			planes[1][i] -= planes[0][i]
			planes[2][i] -= planes[0][i]
		}
	})
	return t
}

// TestHeader reads files with parts that the writer does not make: a different order of the planes, a different number of bits, other
// parameters of the chances, and other predictors.
func TestHeader(t *testing.T) {
	for _, name := range []string{"color", "transparent"} {
		m := movies()[name]
		for _, subtracts := range []bool{false, true} {
			for predictor := range int32(3) {
				changed := copyOf(m)
				o := &options{interlaced: true, quality: 100, adaptation: newAdaptation(5, 0xffffffff/40)}
				c := newWriter([]byte{'F', 'L', 'I', 'F', byte(' ' + 32 + m.channels()), '0', byte(m.Width - 1), byte(m.Height - 1), 0})
				for range m.channels() {
					c.uniform(1, 16, 8)
				}
				changed.setRanges(m.channels())
				changed.reset(changed.Frames[0])
				if m.channels() > alpha {
					changed.hidden = c.flag(changed.blacken())
				}
				c.flag(true)
				c.uniform(1, 128, 5)
				c.uniform(2, 128, 40)
				c.flag(false)
				p := permuteFor(changed, subtracts)
				c.bit(true)
				c.uniform(0, largestNumber, permuteNumber)
				next, err := p.code(c, changed)
				if err != nil {
					t.Fatal(err)
				}
				changed.use(p, next)
				c.bit(false)
				changed.invisible = predictor
				changed.predictor = predictor
				hidden := changed.hidden
				if err := errors.Join(changed.codePixels(c, o), changed.finish(c, hidden)); err != nil {
					t.Fatal(err)
				}
				got, err := Decode(c.finish(), 100, unlimited)
				if err != nil {
					t.Fatal(name, subtracts, predictor, err)
				}
				if d := difference(t, m, got); d > 0 {
					t.Errorf("%s, %v, predictor %d: the largest error is %d", name, subtracts, predictor, d)
				}
			}
		}
	}
}

// TestArchive reads a picture in an archive with other files.
func TestArchive(t *testing.T) {
	m := movies()["gray"]
	entry := func(name string, size int) string { return fmt.Sprintf("%-16s%-32s%-10d`\n", name, "0", size) }
	data := append([]byte(archiveMark+entry("text/", 3)+"abc\n"+entry(archiveName, 0)), write(t, m, Options{})...)
	got, err := Decode(data, 100, unlimited)
	if err != nil {
		t.Fatal(err)
	}
	if d := difference(t, m, got); d > 0 {
		t.Errorf("the largest error is %d", d)
	}
}

// TestRefuse gives damaged files to the reader.
func TestRefuse(t *testing.T) {
	good := write(t, movies()["gray"], Options{})
	many := append([]byte("FLIFQ1\x00\x00"), 0x84, 0x80, 0x00, 0) // 65538 frames.
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"empty":        {nil, format.ErrCorrupt},
		"channels":     {[]byte("FLIF\x121\x00\x00\x00"), format.ErrCorrupt},
		"depth":        {[]byte("FLIF13\x00\x00\x00"), format.ErrCorrupt},
		"size":         {[]byte("FLIF11\xff\xff\xff\xff\xff\xff\xff"), format.ErrCorrupt},
		"new format":   {[]byte("FLIF11\x00\x00\x01"), format.ErrUnsupported},
		"metadata":     {[]byte("FLIF11\x00\x00iCCP\x50"), format.ErrCorrupt},
		"unknown part": {[]byte("FLIF11\x00\x00ABCD\x00\x00"), format.ErrUnsupported},
		"frames":       {many, format.ErrLimit},
		"checksum":     {append(slices.Clone(good[:len(good)-6]), 1, 2, 3, 4, 5, 6), format.ErrCorrupt},
		"archive":      {[]byte(archiveMark + "short"), format.ErrCorrupt},
		"bad archive":  {[]byte(archiveMark + fmt.Sprintf("%60s", "")), format.ErrCorrupt},
	} {
		if _, err := Decode(c.data, 100, unlimited); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if _, err := Decode(good, 100, func(int, int, int, int) error { return format.ErrLimit }); !errors.Is(err, format.ErrLimit) {
		t.Errorf("limit: %v", err)
	}
}

// FuzzDecode makes sure that damaged files do not stop the program.
func FuzzDecode(f *testing.F) {
	for name, m := range movies() {
		if m.Width < 100 {
			data := write(f, m, Options{Interlaced: len(name)%2 == 0})
			if len(data) < 5000 {
				f.Add(data, 100)
			}
			f.Add(data[:len(data)/2], 50)
		}
	}
	small := func(count, width, height, channels int) error {
		if count > 20 || width > 1000 || height > 1000 || count*width*height > 20000 {
			return format.ErrLimit
		}
		return nil
	}
	f.Fuzz(func(_ *testing.T, data []byte, quality int) { _, _ = Decode(data, quality, small) })
}

// BenchmarkCodec measures the two directions with a picture that is similar to a photo.
func BenchmarkCodec(b *testing.B) {
	m := paint(1200, 800, 3, 255, 1, smooth)
	for _, o := range []Options{{}, {Interlaced: true}} {
		data := write(b, m, o)
		b.Run(fmt.Sprintf("encode, interlaced %v", o.Interlaced), func(b *testing.B) {
			b.SetBytes(int64(m.Width * m.Height * 3))
			for b.Loop() {
				write(b, m, o)
			}
		})
		b.Run(fmt.Sprintf("decode, interlaced %v", o.Interlaced), func(b *testing.B) {
			b.SetBytes(int64(m.Width * m.Height * 3))
			for b.Loop() {
				if _, err := Decode(data, 100, unlimited); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

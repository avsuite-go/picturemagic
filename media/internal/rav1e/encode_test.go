// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

package rav1e

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"testing"
)

// synthetic makes an image with smooth areas, edges, lines and noise.
//
// Parameters:
//   - width, height: the size.
//   - s: the settings. The function uses the depth and the sampling.
//   - seed: the number that selects the contents.
func synthetic(width, height int, s Settings, seed uint64) *Picture {
	random := rand.New(rand.NewPCG(seed, 1))
	p := &Picture{Width: width, Height: height}
	largest := 1<<s.Depth - 1
	for plane := range p.Planes {
		w, h, scale := width, height, 1
		if plane > 0 {
			dx, dy := s.Sampling.shifts()
			w, h = (width+1<<dx-1)>>dx, (height+1<<dy-1)>>dy
			scale = 1 << dx
		}
		samples := make([]uint16, w*h)
		slopeX, slopeY, start := random.IntN(7)-3, random.IntN(7)-3, random.IntN(200)+20
		noise := random.IntN(4) * random.IntN(12)
		for i := range samples {
			x, y := i%w*scale, i/w*scale
			v := start + (x*slopeX+y*slopeY)/4
			if (x/23+y/37)%3 == 0 {
				v += 60
			}
			if d := x - y/2; d%29 < 3 {
				v -= 50
			}
			if x/32%2 == 1 && noise > 0 {
				v += random.IntN(noise) - noise/2
			}
			v = v << (s.Depth - 8)
			samples[i] = uint16(max(min(v, largest), 0))
		}
		p.Planes[plane], p.Strides[plane] = samples, w
	}
	return p
}

// TestEncode compares the files with those of the library rav1e. The table has the hashes of these files. The test makes sure that
// all processors calculate the same result.
func TestEncode(t *testing.T) {
	for _, test := range []struct {
		width, height, quantizer, speed, depth int
		sampling                               Sampling
		tiles                                  int
		hash                                   string
	}{
		{1, 1, 128, 8, 8, Sampling420, 1, "88a0e7f80e9dc07a"},
		{64, 64, 1, 8, 8, Sampling420, 1, "6916e9b77e3c4d48"},
		{200, 135, 40, 8, 8, Sampling420, 1, "1e21f2c957284d08"},
		{200, 135, 128, 8, 10, Sampling420, 1, "5b63eba66ee0f44f"},
		{200, 135, 128, 8, 8, Sampling422, 1, "c19712c46e7b8c71"},
		{200, 135, 128, 9, 12, Sampling444, 1, "9d9e82abbe64540b"},
		{200, 135, 255, 10, 8, Sampling444, 1, "d3bd1a97a4414483"},
		{300, 260, 128, 8, 8, Sampling420, 4, "41e12c7dd38678a9"},
	} {
		s := Settings{Quantizer: test.quantizer, Speed: test.speed, Depth: test.depth, Sampling: test.sampling, TileColumns: test.tiles,
			TileRows: test.tiles}
		p := synthetic(test.width, test.height, s, 5)
		file, err := Encode(p, s)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(file)
		if got := hex.EncodeToString(sum[:8]); got != test.hash {
			t.Errorf("%+v: the hash is %s", test, got)
		}
	}
}

// TestErrors uses images that the format cannot contain.
func TestErrors(t *testing.T) {
	for _, test := range []struct{ width, height, depth int }{{0, 1, 8}, {1, 0, 8}, {largestSide + 1, 1, 8}, {1, 1, 9}} {
		if _, err := Encode(&Picture{Width: test.width, Height: test.height}, Settings{Depth: test.depth}); err == nil {
			t.Errorf("%+v: there is no error", test)
		}
	}
}

// BenchmarkEncode measures the encoder.
func BenchmarkEncode(b *testing.B) {
	const width, height = 1024, 768
	for _, speed := range []int{8, 9, 10} {
		for _, depth := range []int{8, 10} {
			b.Run(fmt.Sprintf("speed %d, %d bits", speed, depth), func(b *testing.B) {
				s := Settings{Quantizer: 128, Speed: speed, Depth: depth, TileColumns: 4, TileRows: 4}
				p := synthetic(width, height, s, 5)
				for b.Loop() {
					if _, err := Encode(p, s); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(b.N)*width*height/1e6/b.Elapsed().Seconds(), "Mpixel/s")
			})
		}
	}
}

// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

package kvazaar

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

// picture makes an image with smooth areas, sharp edges and noise.
//
// Parameters:
//   - width, height: the size. The two numbers must be even.
//   - gray: the image has no color.
func picture(width, height int, gray bool) []Plane {
	var planes []Plane
	random := uint32(1)
	for i := range 3 {
		w, h := width, height
		if i > 0 {
			w, h = width/2, height/2
		}
		samples := make([]uint8, w*h)
		for at := range samples {
			x, y := at%w, at/w
			random = random*1664525 + 1013904223
			value := 60 + x*2 + y + i*20
			if (x/24+y/40)%3 == 1 {
				value = 200 - x/2
			}
			if (x/50+y/30)%2 == 1 {
				value += int(random >> 28)
			}
			samples[at] = uint8(value)
		}
		planes = append(planes, Plane{Samples: samples, Stride: w})
		if gray {
			break
		}
	}
	return planes
}

// TestEncode compares the files with those of the C program. The table has the hashes of these files. The test makes sure that all
// processors calculate the same result.
func TestEncode(t *testing.T) {
	for _, test := range []struct {
		width, height, quantizer int
		lossless, gray           bool
		hash                     string
	}{
		{8, 8, 27, false, false, "6cc1c488ca0f8cb9"},
		{200, 136, 0, false, false, "7542d93a85154a96"},
		{200, 136, 12, false, false, "07cf604f6fae0f26"},
		{200, 136, 27, false, false, "986fafcdc23c15d6"},
		{200, 136, 27, false, true, "03f3bc1bc33b9af4"},
		{200, 136, 51, false, false, "bc981fa9266ba381"},
		{200, 136, 27, true, false, "779770368f84c76e"},
		{328, 72, 35, false, false, "07bd945bc66c5aca"},
	} {
		s := Settings{Quantizer: test.quantizer, Lossless: test.lossless, FullRange: true, Primaries: 2, Transfer: 2, Matrix: 2}
		sum := sha256.Sum256(Encode(picture(test.width, test.height, test.gray), test.width, test.height, s))
		if got := hex.EncodeToString(sum[:8]); got != test.hash {
			t.Errorf("%d×%d, quantizer %d, lossless %t, gray %t: the hash is %s", test.width, test.height, test.quantizer, test.lossless,
				test.gray, got)
		}
	}
}

// BenchmarkEncode measures the encoder.
func BenchmarkEncode(b *testing.B) {
	const width, height = 1024, 768
	planes := picture(width, height, false)
	for _, quantizer := range []int{10, 27, 40} {
		b.Run(fmt.Sprint(quantizer), func(b *testing.B) {
			for b.Loop() {
				Encode(planes, width, height, Settings{Quantizer: quantizer, FullRange: true, Primaries: 2, Transfer: 2, Matrix: 2})
			}
			b.ReportMetric(float64(b.N)*width*height/1e6/b.Elapsed().Seconds(), "Mpixel/s")
		})
	}
}

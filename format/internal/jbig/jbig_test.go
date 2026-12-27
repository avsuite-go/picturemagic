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

package jbig

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// artificial returns the image of the figure 38 in T.82.
func artificial(t testing.TB) *Plane {
	p := NewPlane(1960, 1951)
	random, black := uint32(1), 0
	var repeat [8]uint8
	for y := 192; y < p.Height; y++ {
		for x, row := 0, p.Row(y); x < p.Width; x++ {
			if y < 1023 || x>>3&3 == 0 {
				sum := random&1 + random>>2&1 + random>>11&1 + random>>15&1
				random = random<<1 + sum&1
				row[x] = 0
				if random&3 == 0 {
					row[x] = 1
				}
				repeat[x&7] = row[x]
			} else {
				row[x] = repeat[x&7]
			}
			black += int(row[x])
		}
	}
	if black != 861965 {
		t.Fatalf("the image has %d black pixels", black)
	}
	return p
}

// TestStandard compares the sizes of the data with the tables 29 and 32 of T.82.
func TestStandard(t *testing.T) {
	p := artificial(t)
	for _, c := range []struct {
		h    Header
		size int
	}{
		{Header{StripeRows: 1951}, 317384},
		{Header{StripeRows: 1951, Options: optionTwoRows}, 317132},
		{Header{StripeRows: 128, MaxX: 8, Options: optionEqualRows}, 253653},
		{Header{LastLayer: 6, StripeRows: 2, MaxX: 8, Options: optionTypical | optionEqualRows | optionCertain}, 279314},
	} {
		c.h.Planes, c.h.Width, c.h.Height = 1, 1960, 1951
		data, err := c.h.Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) != c.size {
			t.Errorf("%+v: the size is %d and not %d", c.h, len(data), c.size)
		}
		same(t, p, data)
	}
}

// same tells an error if the data do not give the image.
//
// Parameters:
//   - want: the image.
//   - data: the data.
func same(t *testing.T, want *Plane, data []byte) {
	t.Helper()
	h, data, err := ParseHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	planes, rest, err := h.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) > 0 {
		t.Errorf("%+v: %d bytes are not used", h, len(rest))
	}
	if !bytes.Equal(planes[0].pixels, want.pixels) {
		t.Errorf("%+v: the pixels are different", h)
	}
}

// TestRoundTrip writes and reads small images with all types of headers.
func TestRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 2000 {
		p := NewPlane(1+r.IntN(70), 1+r.IntN(70))
		for y := range p.Height {
			row := p.Row(y)
			for x := range row {
				switch i % 4 {
				case 0:
					row[x] = uint8(r.IntN(2))
				case 1: // Areas with sharp edges.
					row[x] = uint8((x/16 + y/11) & 1)
				case 2: // Dots with a regular distance.
					row[x] = uint8(x % 6 / 4)
				}
			}
		}
		h := NewHeader(p.Width, p.Height, r.IntN(8))
		h.StripeRows, h.Options = uint32(1+r.IntN(20)), uint8(r.IntN(8)<<3|r.IntN(2)<<2)
		for h.Order = uint8(r.IntN(16)); loops[h.Order&7] == ""; h.Order = uint8(r.IntN(16)) {
		}
		data, err := h.Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		same(t, p, data)
	}
}

// TestPredictions compares the numbers of certain pixels with the table 18 of T.82.
func TestPredictions(t *testing.T) {
	want := []int{20, 108, 526, 1044}
	for i, list := range usualPredictions() {
		if n := len(list) - bytes.Count(list, []byte{unknown}); n != want[i] {
			t.Errorf("the position %d has %d certain pixels and not %d", i, n, want[i])
		}
	}
	data := make([]byte, 0, predictionSize)
	n := 0
	for _, list := range usualPredictions() {
		for _, v := range list {
			if n%4 == 0 {
				data = append(data, 0)
			}
			data[n/4] |= v << (6 - n%4*2)
			n++
		}
	}
	if got := fmt.Sprint(*readPredictions(data)); got != fmt.Sprint(*usualPredictions()) {
		t.Error("the predictions of a file are different")
	}
}

// TestMarkers reads data with markers that the encoder does not write.
func TestMarkers(t *testing.T) {
	p := NewPlane(40, 30)
	for y := range p.Height {
		p.Row(y)[y] = 1
	}
	h := NewHeader(40, 30, 1)
	h.StripeRows, h.Options = 5, h.Options|optionNewHeight
	data, err := h.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	comment := []byte{0xff, markerComment, 0, 0, 0, 3, 1, 2, 3}
	same(t, p, bytes.Join([][]byte{data[:HeaderSize], data[HeaderSize:]}, comment))
	// The header has more rows, and the end of the data has the correct number.
	data[11] = 200
	h.Order, data[18] = orderStripes|orderMiddle, orderStripes|orderMiddle
	height := []byte{0xff, markerHeight, 0, 0, 0, 30, 0xff, markerEnd}
	h.Height = 30
	fresh, err := h.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	fresh[11] = 200
	same(t, p, append(fresh, height...))
	for _, bad := range []string{"", "ff04", "ff0500000100", "ff06000000000100", "ff0600000000fe00", "ff0700", "ff0705"} {
		marker, err := hex.DecodeString(bad)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.Decode(marker); err == nil {
			t.Errorf("the marker %q gives no error", strings.ToUpper(bad))
		}
	}
}

// FuzzDecode makes sure that no data stop the program.
func FuzzDecode(f *testing.F) {
	p := NewPlane(20, 30)
	data, _ := NewHeader(20, 30, 2).Encode(p)
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		if h, data, err := ParseHeader(data); err == nil && h.Width < 1000 && h.Height < 1000 && h.Planes < 5 {
			h.Decode(data)
		}
	})
}

// BenchmarkJBIG measures the two directions.
func BenchmarkJBIG(b *testing.B) {
	p := artificial(b)
	for _, layers := range []int{0, 2} {
		h := NewHeader(p.Width, p.Height, layers)
		data, err := h.Encode(p)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprint("Encode/", layers), func(b *testing.B) {
			for b.Loop() {
				h.Encode(p)
			}
		})
		b.Run(fmt.Sprint("Decode/", layers), func(b *testing.B) {
			for b.Loop() {
				h, rest, _ := ParseHeader(data)
				h.Decode(rest)
			}
		})
	}
}

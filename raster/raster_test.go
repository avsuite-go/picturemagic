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

package raster

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// TestIntegers makes sure that a change to samples and back gives the same integers.
func TestIntegers(t *testing.T) {
	for v := range 1 << 16 {
		if got := To16(From16(uint16(v))); got != uint16(v) {
			t.Fatalf("16 bits: %d gives %d", v, got)
		}
		if got := To8(From8(uint8(v))); got != uint8(v) {
			t.Fatalf("8 bits: %d gives %d", uint8(v), got)
		}
		if v <= 1023 {
			if got := ToRange(FromRange(uint64(v), 1023), 1023); got != uint64(v) {
				t.Fatalf("10 bits: %d gives %d", v, got)
			}
		}
	}
}

// TestClamp examines samples outside of the usual range.
func TestClamp(t *testing.T) {
	for _, v := range []float32{float32(math.NaN()), float32(math.Inf(-1)), -1, 0} {
		if To8(v) != 0 || To16(v) != 0 || To32(v) != 0 || ToRange(v, 100) != 0 {
			t.Errorf("%v does not give 0", v)
		}
	}
	for _, v := range []float32{Max, Max + 1, float32(math.Inf(1))} {
		if To8(v) != math.MaxUint8 || To16(v) != math.MaxUint16 || To32(v) != math.MaxUint32 || ToRange(v, 100) != 100 {
			t.Errorf("%v does not give the highest integer", v)
		}
	}
}

// TestHalf changes each number with 16 bits to 32 bits and back. NaN can change its bits.
func TestHalf(t *testing.T) {
	for v := range 1 << 16 {
		wide := fromHalf(uint16(v))
		if got := toHalf(wide); got != uint16(v) && wide == wide {
			t.Fatalf("%#04x gives %v and %#04x", v, wide, got)
		}
	}
}

// TestNew examines sizes that are not possible, and the positions of the channels.
func TestNew(t *testing.T) {
	for _, size := range [][2]int{{0, 1}, {1, -1}, {math.MaxInt, 1}, {math.MaxInt / 4, 2}} {
		if _, err := New(size[0], size[1], SRGB); !errors.Is(err, ErrSize) {
			t.Errorf("%v: the error is %v", size, err)
		}
	}
	m, err := New(2, 3, CMYK, Alpha)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Pix) != 2*3*5 || m.Offset(Black) != 3 || m.Offset(Alpha) != 4 || m.Has(Index) {
		t.Errorf("the channels are %v with %d samples", m.Channels(), len(m.Pix))
	}
}

// TestNewLike makes sure that a new image has the same details, and that a change to it does not change the first image.
func TestNewLike(t *testing.T) {
	a, err := New(2, 1, GRAY, Alpha)
	if err != nil {
		t.Fatal(err)
	}
	a.Orientation = RightTop
	a.Profiles.Set("icc", []byte{1})
	b, err := a.NewLike(1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Channels(), b.Channels()) || b.Orientation != RightTop || b.Profiles.Len() != 1 {
		t.Errorf("the new image has the channels %v and the details %+v", b.Channels(), b.Metadata)
	}
	b.Profiles.Delete("ICC")
	if _, found := a.Profiles.Get("icc"); !found {
		t.Error("the first image has lost its profile")
	}
}

// TestCompression makes sure that each name has its value.
func TestCompression(t *testing.T) {
	for want, name := range map[Compression]string{CompressionZstd: "ZSTD", CompressionNone: "none", CompressionUnknown: "undefined"} {
		if got, known := ParseCompression(name); got != want || !known {
			t.Errorf("%s gives %v, %v", name, got, known)
		}
	}
	if _, known := ParseCompression("x"); known {
		t.Error("the name x is known")
	}
}

// TestProperties makes sure that the names ignore the case of the letters and that the order stays the same.
func TestProperties(t *testing.T) {
	var p Properties
	p.Set("b", "1")
	p.Set("a", "2")
	p.Set("B", "3")
	text := ""
	for name, value := range p.All {
		text += name + value
	}
	if text != "b3a2" {
		t.Errorf("the properties are %q", text)
	}
}

// TestParseType reads the names of the types.
func TestParseType(t *testing.T) {
	for text, want := range map[string]Type{
		"bilevel": Bilevel, "PaletteMatte": PalettedAlpha, "TrueColorAlpha": TrueColorAlpha, "Undefined": TypeUnknown,
	} {
		if got, ok := ParseType(text); !ok || got != want {
			t.Errorf("%s gives %v, %v", text, got, ok)
		}
	}
	if _, ok := ParseType("matte"); ok {
		t.Error("the function accepts a name that is not known")
	}
}

// TestParseSelection reads the argument of the option "-channel".
func TestParseSelection(t *testing.T) {
	for text, want := range map[string]Selection{
		"RGB": Select(Red, Green, Blue), "cmyk": Select(Red, Green, Blue, Black), "red,Alpha": Select(Red, Alpha), "default": 0,
		"All": Select(Red, Green, Blue, Black, Alpha), "RGB,sync": Select(Red, Green, Blue) | Synced, "S": Select(Green),
	} {
		if got, ok := ParseSelection(text); !ok || got != want {
			t.Errorf("%s gives %b, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "RGX", "red,purple"} {
		if got, ok := ParseSelection(text); ok {
			t.Errorf("%q gives %b", text, got)
		}
	}
	if s := Select(Red) | Synced; s.All() || !s.Synced() || !s.Has(Red) || s.Has(Alpha) || Selection(0).Has(Index) {
		t.Error("the functions of the selection are not correct")
	}
}

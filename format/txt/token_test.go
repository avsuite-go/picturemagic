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

package txt

import (
	"slices"
	"testing"
)

// TestNext examines the rules for the parts of a text.
func TestNext(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{" 1,2.5 -3e2\t+.5%", []string{"1", ",", "2.5", "-3e2", "+.5%"}},
		{"0,0: (255,10%)", []string{"0", ",", "0", ":", "(", "255", ",", "10%", ")"}},
		{"fill rgb(1, 2,3) stroke:#ff0", []string{"fill", "rgb(1, 2,3)", "stroke", ":", "#ff0"}},
		{`"a \" b"'c'` + "`d'{e f}", []string{`a " b`, "c", "d", "e f"}},
		{"url(#name) <a b=1/>x//", []string{"name", "<a", "b", "=", "1", "/>", "x//"}},
		{"nan NanumGothic inf infinite -x M10-5", []string{"nan", "NanumGothic", "inf", "infinite", "-", "x", "M10-5"}},
		{"0x1Fz a(b", []string{"0x1F", "z", "a(b"}},
	} {
		var got []string
		for rest := c.text; rest != ""; {
			var part string
			part, rest = next(rest)
			got = append(got, part)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, but the correct parts are %q", c.text, got, c.want)
		}
	}
}

// FuzzNext makes sure that each call uses some text.
func FuzzNext(f *testing.F) {
	f.Add(`a(b) "c\"" 1e5% <x/>`)
	f.Fuzz(func(t *testing.T, text string) {
		for text != "" {
			_, rest := next(text)
			if len(rest) >= len(text) {
				t.Fatalf("%q after %q", rest, text)
			}
			text = rest
		}
	})
}

// BenchmarkNext measures one line of a text image.
func BenchmarkNext(b *testing.B) {
	for b.Loop() {
		for rest := "10,20: (65535,1000,12345)  #FFFF03E83039  srgb(100%,1.5259%,18.837%)"; rest != ""; {
			_, rest = next(rest)
		}
	}
}

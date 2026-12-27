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

package ttf

import (
	"os"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
)

// TestSamples compares the samples of the fonts with the C program.
func TestSamples(t *testing.T) {
	magick := reftest.Find(t)
	for file, name := range map[string]string{testfonts.TrueType: "TTF", testfonts.OpenType: "OTF", testfonts.Type1: "PFB"} {
		data, err := os.ReadFile(testfonts.Path(t, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, settings := range [][]string{nil, {"-background", "navy", "-fill", "yellow", "-gravity", "south"}} {
			o := &format.DecodeOptions{}
			for i := 0; i < len(settings); i += 2 {
				o.Defines.Set(settings[i][1:], settings[i+1])
			}
			got, err := format.Find(name).Read(data, o)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, data, name, settings...), 0)
		}
	}
}

// TestDamaged makes sure that a damaged font gives an error.
func TestDamaged(t *testing.T) {
	if _, err := format.Find("TTF").Read([]byte("no font"), nil); err == nil {
		t.Error("there is no error")
	}
}

// BenchmarkSample measures the time for a sample.
func BenchmarkSample(b *testing.B) {
	data, err := os.ReadFile(testfonts.Path(b, testfonts.TrueType))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := format.Find("TTF").Read(data, nil); err != nil {
			b.Fatal(err)
		}
	}
}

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

package fx

import (
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// BenchmarkApply measures some expressions with a color image.
func BenchmarkApply(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	o := Options{Images: []Image{{Image: m}, {Image: m}}}
	for _, text := range []string{"u*0.5+v*0.5", "(p[-1,0]+p[1,0]+p[0,-1]+p[0,1])/4", "xx=i/w-0.5;yy=j/h-0.5;rr=hypot(xx,yy);u*(1-rr)", "u.p{i/2,j/2}"} {
		b.Run(text, func(b *testing.B) {
			for b.Loop() {
				p, err := Compile(text, o)
				if err != nil {
					b.Fatal(err)
				}
				if _, err = p.Apply(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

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

// Changed: ported to Go from MagickCore/fx.c in ImageMagick 7.1.2-39.

// Package fx calculates the samples of an image with an expression, such as "u*0.5+v*0.5".
//
// [Compile] changes the expression into a [Program] for a simple machine with a stack. The program can then calculate one value with
// [Program.Value], or an image with [Program.Apply].
package fx

import (
	"io"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// All is a channel for [Program.Value]. The value then does not belong to one channel. The samples are those of the first channel,
// and the statistics are those of all channels.
const All = raster.Alpha + 1

// Image is one image that an expression can use, with its settings.
type Image struct {
	*raster.Image
	Channels      raster.Selection
	Virtual       transform.VirtualPixel // The method for the positions outside of the image.
	Interpolation transform.Interpolation
	Bytes         int64  // The size of the file.
	Name          string // The name for the messages of the function debug().
}

// Options has the images and the settings for [Compile].
type Options struct {
	Images []Image
	Index  int // The position in Images of the image that the expression calculates. It is the image "s".

	// Property returns the text for an escape such as "%[width]". Artifact returns the value of a setting. The second result of
	// Artifact tells if there is such a setting. The two functions can be nil.
	Property func(escape string) string
	Artifact func(name string) (value string, found bool)

	Seed      *uint64   // With the same number, the function rand() always gives the same numbers. Nil gives different numbers each time.
	Log       io.Writer // The function debug() writes here. It can be nil.
	Precision int       // The number of digits for the function debug().
}

// Program is a compiled expression.
type Program struct {
	o          Options
	views      []*transform.View
	code       []instruction
	variables  int                             // The number of variables.
	statistics []func() *statistics.Statistics // For each image, a function that calculates the statistics only one time.
	inOrder    bool                            // Only one goroutine can calculate the pixels, one after the other.
}

// Apply calculates all samples of an image. It returns a new image. The channels that are not in the selection of the image do not
// change.
func (p *Program) Apply() (*raster.Image, error) {
	m := p.o.Images[p.o.Index]
	result, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if &result.Pix[0] == &m.Pix[0] {
		result = result.Clone()
	}
	result = result.SetMasks(nil, nil)
	channels, n := result.Offsets(m.Channels), len(result.Channels())
	var failure atomic.Pointer[error]
	work := func(y, end int) {
		machine, err := p.newMachine()
		for ; err == nil && y < end && failure.Load() == nil; y++ {
			row := result.Row(y)
			for x := 0; err == nil && x < m.Width(); x++ {
				for _, i := range channels {
					var v float64
					if v, err = machine.run(result.Channels()[i], x, y); err != nil {
						break
					}
					if v == v { // A result that is not a number becomes 0.
						row[x*n+i] = float32(raster.Max * v)
					} else {
						row[x*n+i] = 0
					}
				}
			}
		}
		if err != nil {
			failure.Store(&err)
		}
	}
	if p.inOrder {
		work(0, m.Height())
	} else {
		parallel.Rows(m.Height(), work)
	}
	if err := failure.Load(); err != nil {
		return nil, *err
	}
	return result, nil
}

// Value calculates the expression for one pixel.
//
// Parameters:
//   - channel: the channel for samples without a different channel in the expression, or [All].
//   - x, y: the position of the pixel.
func (p *Program) Value(channel raster.Channel, x, y int) (float64, error) {
	m, err := p.newMachine()
	if err != nil {
		return 0, err
	}
	return m.run(channel, x, y)
}

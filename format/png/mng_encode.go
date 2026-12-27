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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// excludedInAnimation has the chunks that an image in an animation does not have. The animation has some of them one time.
var excludedInAnimation = []string{"bkgd", "canv", "chrm", "date", "gama", "iccp", "offs", "srgb", "text", "trns", "zccp", "ztxt"}

// animationWriter writes an MNG file. It has the state between the images.
type animationWriter struct {
	chunkWriter
	images []*raster.Image

	page      raster.Page
	ticks     int  // The number of ticks in a second, or 0 for a file without times.
	positions bool // An image is not at the position 0, thus the file has the chunks DEFI.
	frames    bool // The file has the chunks FRAM.
	jpeg      bool // The images are JNG images.

	delay               int
	framing, oldFraming int
	x, y                int
}

// encodeAnimation writes an MNG file. It is the function [format.Format.Encode].
func encodeAnimation(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	a := animationWriter{chunkWriter: chunkWriter{w: w}, images: images, jpeg: o.Compression == raster.CompressionJPEG, framing: framingKeep, oldFraming: framingKeep}
	transparency, last := a.examine()
	_, a.err = io.WriteString(w, animationSignature)
	a.header(transparency)
	if _, found := o.Defines.Get("mng:need-cacheoff"); found {
		a.chunk("nEED", []byte("CACHEOFF"))
	}
	if n := images[0].Animation.Iterations; len(images) > 1 && n != 1 {
		if n == 0 {
			n = math.MaxInt32
		}
		a.chunk("TERM", []byte{3, 0}, put32(a.time(last, images[0]), uint32(n)))
	}
	sameResolution := a.sharedChunks()
	sameColors := equalChromaticities(images)
	files := compressAll(len(images), func(w io.Writer, i int) error {
		if a.jpeg {
			j := jngWriter{chunkWriter: chunkWriter{w: w}, m: images[i], o: o, inside: true}
			j.sameResolution, j.sameColors = sameResolution, sameColors
			return j.write()
		}
		return writeImage(w, images[i], a.settings(images[i], o, sameResolution))
	})
	for i, m := range images {
		a.before(m)
		file := <-files[i]
		if a.err == nil {
			a.err = file.err
		}
		if a.err == nil {
			_, a.err = w.Write(file.data)
		}
		a.after(m)
	}
	a.chunk("MEND")
	return a.err
}

// compressed has the chunks of one image.
type compressed struct {
	data []byte
	err  error
}

// compressAll writes images to memory, some of them at the same time. The result has a channel for each image. The caller must
// receive from the channels in their order, because the next images wait for this.
//
// Parameters:
//   - n: the number of images.
//   - write: writes one image.
func compressAll(n int, write func(w io.Writer, i int) error) []chan compressed {
	results := make([]chan compressed, n)
	for i := range results {
		results[i] = make(chan compressed)
	}
	var next atomic.Int64
	for range min(n, runtime.GOMAXPROCS(0)) {
		go func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				var b bytes.Buffer
				err := write(&b, i)
				results[i] <- compressed{b.Bytes(), err}
			}
		}()
	}
	return results
}

// pageOf returns the page of an image. If the image has no page, it is as large as the image.
func pageOf(m *raster.Image) raster.Page {
	p := m.Page
	if p.Width == 0 {
		p.Width = m.Width()
	}
	if p.Height == 0 {
		p.Height = m.Height()
	}
	return p
}

// examine sets the fields for the full animation. The results tell if there is an image with an alpha channel, and the delay for the
// end of the animation.
func (a *animationWriter) examine() (transparency bool, last int) {
	first := a.images[0]
	a.page = pageOf(first)
	repeats := false
	for _, m := range a.images {
		moved := m.Page.X != 0 || m.Page.Y != 0
		alpha := m.Has(raster.Alpha)
		small := m.Width() < a.page.Width && m.Height() < a.page.Height
		a.positions = a.positions || moved
		transparency = transparency || alpha
		repeats = repeats || m.Animation.Iterations != 0
		last = m.Animation.Delay
		a.frames = a.frames || m.Animation.Dispose >= raster.DisposeBackground && (alpha || moved || small) ||
			last != first.Animation.Delay || last > m.Animation.Ticks
	}
	if !a.frames {
		if last == 0 && repeats && len(a.images) > 1 {
			last = 10 // ImageMagick does this for files without delays, because they would play too fast.
		}
		if last != 0 {
			a.ticks = first.Animation.Ticks / last
		}
		if last > 50 {
			a.ticks = 2
		}
		if last > 75 {
			a.ticks = 1
		}
		// Some delays are not exact without the chunk FRAM.
		exact := last <= 2 || slices.Contains([]int{4, 5, 10, 20, 25, 50, first.Animation.Ticks}, last)
		a.frames = last > 125 || a.positions && !exact
	}
	if a.frames {
		a.ticks = first.Animation.Ticks
	}
	return transparency, last
}

// time changes the delay of an image to the unit of the file.
//
// Parameters:
//   - delay: the delay.
//   - m: the image, which has the old unit.
func (a *animationWriter) time(delay int, m *raster.Image) uint32 {
	return uint32(uint64(a.ticks) * uint64(max(delay, 0)) / uint64(max(m.Animation.Ticks, 1)))
}

// header writes the chunk MHDR.
//
// Parameters:
//   - transparency: an image has an alpha channel.
func (a *animationWriter) header(transparency bool) {
	simplicity := uint32(simplicityValid)
	if a.positions || a.frames {
		simplicity |= simplicityFrames
	}
	if transparency {
		simplicity |= simplicityTransparency
	}
	if a.jpeg {
		simplicity |= simplicityJPEG
	}
	// The three zeros are the number of layers, the number of frames, and the time. They are not known.
	a.chunk("MHDR", put32(uint32(a.page.Width), uint32(a.page.Height), uint32(a.ticks), 0, 0, 0, simplicity))
}

// equal tells if a value is the same in all images. For only one image the result is false, because the image can have its own chunk.
//
// Parameters:
//   - value: returns the value of an image.
func equal[V comparable](images []*raster.Image, value func(*raster.Image) V) bool {
	first := value(images[0])
	return len(images) > 1 && !slices.ContainsFunc(images[1:], func(m *raster.Image) bool { return value(m) != first })
}

// equalChromaticities tells if the positions of the colors are the same in all images.
func equalChromaticities(images []*raster.Image) bool {
	return equal(images, func(m *raster.Image) raster.Primaries {
		if p := chromaticities(m); p != nil {
			return *p
		}
		return raster.Primaries{}
	})
}

// sharedChunks writes the chunks that apply to all images. The result tells if the images have the same resolution.
func (a *animationWriter) sharedChunks() bool {
	images, m := a.images, a.images[0]
	if (m.Space == raster.SRGB || m.Intent != raster.IntentUnknown) && equal(images, func(m *raster.Image) raster.Intent { return m.Intent }) {
		a.chunk("sRGB", []byte{byte(max(0, slices.Index(intents[:], m.Intent)))})
	} else {
		if m.Gamma != 0 && equal(images, func(m *raster.Image) float64 { return m.Gamma }) {
			a.chunk("gAMA", put32(fixed(m.Gamma)))
		}
		if p := chromaticities(m); p != nil && equalChromaticities(images) {
			a.chunk("cHRM", pointsData(p))
		}
	}
	sameResolution := equal(images, func(m *raster.Image) raster.Resolution { return m.Resolution })
	if m.Resolution.X != 0 && m.Resolution.Y != 0 && sameResolution {
		a.chunk("pHYs", resolutionData(&m.Resolution))
	}
	if page := pageOf(m); m.Has(raster.Alpha) || page.X > 0 || page.Y > 0 || page.Width+page.X < a.page.Width || page.Height+page.Y < a.page.Height {
		b := &m.Background
		color := put16(raster.To16(b.Red), raster.To16(b.Green), raster.To16(b.Blue))
		a.chunk("BACK", color)
		if equal(images, func(m *raster.Image) raster.Color {
			return raster.Color{Red: m.Background.Red, Green: m.Background.Green, Blue: m.Background.Blue}
		}) {
			a.chunk("bKGD", color)
		}
	}
	return sameResolution
}

// settings returns the settings for one image.
//
// Parameters:
//   - m: the image.
//   - o: the options for the full file.
//   - sameResolution: the animation has the resolution.
func (a *animationWriter) settings(m *raster.Image, o *format.EncodeOptions, sameResolution bool) *settings {
	// The defines of the format PNG have no effect here.
	s := parseSettings(m, &format.EncodeOptions{Name: "PNG", Quality: o.Quality, Interlace: o.Interlace, Compression: o.Compression})
	for _, name := range excludedInAnimation {
		s.excluded[name] = true
	}
	s.excluded["phys"] = sameResolution
	return &s
}

// before writes the position and the delay of an image.
func (a *animationWriter) before(m *raster.Image) {
	if a.positions && len(a.images) > 1 && (m.Page.X != a.x || m.Page.Y != a.y) {
		a.x, a.y = m.Page.X, m.Page.Y
		// The image is the object 0. It is visible.
		a.chunk("DEFI", make([]byte, 4), put32(uint32(int32(a.x)), uint32(int32(a.y))))
	}
	if m.Animation.Dispose >= raster.DisposeBackground {
		a.framing = framingClearImage
	}
	if !a.frames {
		if m.Animation.Dispose == raster.DisposePrevious && a.err == nil {
			a.err = fmt.Errorf("an image that goes back to the previous image: %w", format.ErrUnsupported)
		}
		return
	}
	if len(a.images) == 1 || m.Animation.Delay == a.delay && a.framing == a.oldFraming {
		return
	}
	data := []byte{byte(a.framing)}
	if m.Animation.Delay != a.delay {
		data = append(data, 0, 2, 0, 0, 0) // There is no name. The delay also applies to the next images.
		data = append(data, put32(a.time(m.Animation.Delay, m))...)
		a.delay = m.Animation.Delay
	}
	a.chunk("FRAM", data)
	a.oldFraming = a.framing
}

// after tells the reader to clear the area of an image, if this is necessary. As in ImageMagick, this is not for JNG images.
func (a *animationWriter) after(m *raster.Image) {
	if a.jpeg || !a.frames || m.Animation.Dispose != raster.DisposeBackground {
		return
	}
	a.framing = framingClearImage
	if !a.positions && (m.Width() != a.page.Width || m.Height() != a.page.Height) {
		// The flags select a delay of 0 and a clip, which both apply only to the next frame.
		a.chunk("FRAM", []byte{framingClearFrame, 0, 1, 0, 1, 0}, put32(0), []byte{0}, put32(0, uint32(m.Width()), 0, uint32(m.Height())))
		a.oldFraming, a.framing = framingClearFrame, framingKeep
	}
}

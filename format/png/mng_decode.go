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
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the values for the chunk FRAM. They tell what occurs before each image.
const (
	framingKeep       = 1 // Keep the pixels. Each image has a delay.
	framingClearImage = 3 // Clear the area before each image. Each image has a delay.
	framingClearFrame = 4 // Clear the area at the start of a frame, which can have several images.
)

// These are the bits of a value in the header that tells which chunks the file can have.
const (
	simplicityValid        = 1 // The other bits are correct.
	simplicityFrames       = 2 // There are chunks for the frames and for the positions.
	simplicityTransparency = 8
)

const (
	largestPage    = 65535 // The largest width and height of an animation.
	largestObjects = 256   // The number of objects that a file can have.
	largestSteps   = 1e6   // The number of chunks that the reader can read again, because of loops.

	defaultTicks = 100 // The unit of the delays in an image, as a part of a second.
)

// box is an area of the animation. The right and the bottom side are not a part of it.
type box struct{ left, right, top, bottom int }

func (b box) width() int  { return max(0, b.right-b.left) }
func (b box) height() int { return max(0, b.bottom-b.top) }

// intersect returns the area that is in both boxes.
func (b box) intersect(o box) box {
	return box{max(b.left, o.left), min(b.right, o.right), max(b.top, o.top), min(b.bottom, o.bottom)}
}

// signed reads a number with a sign.
func signed(data []byte) int { return int(int32(binary.BigEndian.Uint32(data))) }

// readBox reads a box from a chunk.
//
// Parameters:
//   - old: the old box. If the first byte is not 0, the numbers are a change of this box.
//   - data: 17 bytes.
func readBox(old box, data []byte) box {
	b := box{signed(data[1:]), signed(data[5:]), signed(data[9:]), signed(data[13:])}
	if data[0] != 0 {
		b = box{b.left + old.left, b.right + old.right, b.top + old.top, b.bottom + old.bottom}
	}
	return b
}

// object has the state of the images with one number. Most files have only the number 0.
type object struct {
	exists, frozen, invisible bool

	x, y int
	clip box
}

// shared has the chunks of an animation that apply to all its images. An image with its own chunk does not use them.
type shared struct {
	page       raster.Page // The size of the animation, and the position of the next image.
	palette    []byte
	alphas     []byte // The alpha values of the palette.
	background *raster.Color
	gamma      uint32
	points     *points
	intent     raster.Intent
	resolution []byte
}

// inherit adds the information of the animation that the image does not have.
//
// Parameters:
//   - s: the chunks of the animation.
func (d *decoder) inherit(s *shared) {
	if d.colors.gamma == 0 {
		d.colors.gamma, d.colors.inherited = s.gamma, true
	}
	if d.colors.points == nil {
		d.colors.points = s.points
	}
	if d.resolution == nil {
		d.resolution = s.resolution
	}
}

// loop is one level of the repetitions in a file.
type loop struct {
	active bool
	left   int
	start  format.Source // The file at the start of the loop.
}

// animation reads an MNG file. It has the state between the chunks.
type animation struct {
	*format.Source
	o      *format.DecodeOptions
	images []*raster.Image
	layer  *box // The area of a layer with the color of the background. The next image replaces it, as in ImageMagick.
	shared

	ticks      uint32 // The number of ticks in a second. The value 0 is for a file without times.
	simplicity uint32
	layered    bool // Show the background and the images as layers.
	background raster.Color

	frame, clip             box // The full area, and the area where the images are visible.
	defaultClip, oldClip    box
	hasFrame                bool // There was a chunk FRAM, thus the clip has priority.
	framing                 int
	delay, defaultDelay     int
	finalDelay, repetitions uint32

	object  int // The number of the next image.
	objects [largestObjects]object
	loops   [256]loop
	skipped int // The loop with 0 repetitions, or a negative number.
	steps   int // The number of chunks that the reader examined.

	magnification
}

// decodeAnimation reads an MNG file. It is the function [format.Format.Decode].
func decodeAnimation(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if string(s.Next(len(animationSignature))) != animationSignature {
		return nil, fmt.Errorf("there is no signature: %w", format.ErrCorrupt)
	}
	a := &animation{Source: s, o: o, background: raster.White, framing: framingKeep, finalDelay: 1, repetitions: 1, skipped: -1}
	if err := a.header(); err != nil {
		return nil, err
	}
	for {
		start := *s
		c, err := a.next()
		if err != nil {
			return nil, err
		}
		if c.name == "MEND" {
			break
		}
		if c.name == "IHDR" {
			*s = start
			err = a.image()
		} else {
			err = a.chunk(c)
		}
		if err != nil {
			return nil, fmt.Errorf("chunk %s: %w", c.name, err)
		}
	}
	return a.finish()
}

// header reads the chunk MHDR.
func (a *animation) header() error {
	c, err := readChunk(a.Source, true)
	if err != nil {
		return err
	}
	if c.name != "MHDR" || len(c.data) != 28 {
		return fmt.Errorf("the chunk %s with %d bytes is not a header: %w", c.name, len(c.data), format.ErrCorrupt)
	}
	number := func(i int) uint32 { return binary.BigEndian.Uint32(c.data[4*i:]) }
	width, height := number(0), number(1)
	if width > largestPage || height > largestPage {
		return fmt.Errorf("%d×%d pixels: %w", width, height, format.ErrLimit)
	}
	if width == 0 || height == 0 {
		return fmt.Errorf("the animation has no size: %w", format.ErrCorrupt)
	}
	a.page.Width, a.page.Height = int(width), int(height)
	if a.ticks = number(2); a.ticks != 0 {
		a.defaultDelay = int(defaultTicks / a.ticks)
	}
	a.delay = a.defaultDelay
	a.simplicity = number(6)
	a.layered = a.simplicity == 0 || a.simplicity&^(simplicityValid|simplicityTransparency) != 0
	a.frame = box{0, int(width), 0, int(height)}
	a.clip, a.defaultClip, a.oldClip = a.frame, a.frame, a.frame
	for i := range a.objects {
		a.objects[i].clip = a.frame
	}
	a.objects[0].exists = true
	return nil
}

// time changes a time of the file to the unit of the images.
func (a *animation) time(v uint32) int {
	if a.ticks == 0 {
		return math.MaxInt32
	}
	return int(min(defaultTicks*uint64(v)/uint64(a.ticks), math.MaxInt32))
}

// next reads a chunk. The loops in a small file must not need a very long time.
func (a *animation) next() (chunk, error) {
	if a.steps++; a.steps > largestSteps+a.Size()/12 { // The smallest chunk has 12 bytes.
		return chunk{}, fmt.Errorf("the loops are too long: %w", format.ErrLimit)
	}
	return readChunk(a.Source, true)
}

// skipImage goes to the end of an image without reading it.
func (a *animation) skipImage() error {
	for {
		if c, err := a.next(); err != nil || c.name == "IEND" {
			return err
		}
	}
}

// chunk reads a chunk that is not a part of an image. It ignores chunks that are not known.
func (a *animation) chunk(c chunk) error {
	data := c.data
	switch c.name {
	case "TERM":
		if len(data) > 9 && data[0] == 3 {
			a.finalDelay, a.repetitions = binary.BigEndian.Uint32(data[2:]), binary.BigEndian.Uint32(data[6:])
			if a.repetitions == math.MaxInt32 {
				a.repetitions = 0
			}
			if len(a.images) > 0 {
				a.images[len(a.images)-1].Animation.Iterations = int(int32(a.repetitions))
			}
		}
	case "BACK":
		if len(data) > 6 && data[6] != 0 {
			a.background = color16(data)
		}
	case "FRAM":
		a.startFrame(data)
	case "DEFI":
		return a.define(data)
	case "CLIP", "MOVE":
		if len(data) > 3 {
			a.moveObjects(data, c.name == "CLIP")
		}
	case "SAVE":
		for i := 1; i < len(a.objects); i++ {
			a.objects[i].frozen = a.objects[i].exists
		}
	case "DISC", "SEEK":
		if len(data) == 0 || len(data)%2 != 0 || c.name == "SEEK" {
			for i := 1; i < len(a.objects); i++ {
				a.discard(i)
			}
			return nil
		}
		for ; len(data) > 0; data = data[2:] {
			a.discard(int(binary.BigEndian.Uint16(data)))
		}
	case "LOOP", "ENDL":
		if c.name == "LOOP" {
			a.startLoop(data)
		} else if len(data) > 0 {
			a.endLoop(data[0])
		}
	case "MAGN":
		return a.setMagnification(data)
	case "JHDR", "DHDR", "BASI", "CLON", "PAST", "SHOW":
		return format.ErrUnsupported // Also ImageMagick has only JHDR, and that only with a library for JPEG.
	default:
		a.shared.set(c)
	}
	return nil
}

// color16 returns the color from the first six bytes.
func color16(data []byte) raster.Color {
	number := func(i int) float32 { return raster.From16(binary.BigEndian.Uint16(data[2*i:])) }
	return raster.Color{Red: number(0), Green: number(1), Blue: number(2), Alpha: raster.Max}
}

// set reads a chunk that applies to all images after it. A chunk with a different size removes the information.
func (s *shared) set(c chunk) {
	data := c.data
	switch c.name {
	case "bKGD":
		if s.background = nil; len(data) > 5 {
			color := color16(data)
			s.background = &color
		}
	case "PLTE":
		if s.palette = nil; len(data) < 769 {
			s.palette = data[:len(data)/3*3]
		}
	case "tRNS":
		s.alphas = data
	case "gAMA":
		if s.gamma = 0; len(data) == 4 {
			s.gamma = binary.BigEndian.Uint32(data)
		}
	case "cHRM":
		if s.points = nil; len(data) == 4*len(s.points) {
			s.points = &points{}
			for i := range s.points {
				s.points[i] = int32(binary.BigEndian.Uint32(data[4*i:]))
			}
		}
	case "sRGB":
		if s.intent = raster.IntentUnknown; len(data) > 0 && int(data[0]) < len(intents) {
			s.intent = intents[data[0]]
		}
	case "pHYs":
		if s.resolution = nil; len(data) > 8 {
			s.resolution = data[:9]
		}
	}
}

// startFrame reads the chunk FRAM. It has the framing mode, a name, four flags, and then the values that the flags select. A flag with
// the value 2 changes also the usual value.
func (a *animation) startFrame(data []byte) {
	if len(a.images) > 0 && a.layer == nil && a.framing%2 == 0 {
		a.images[len(a.images)-1].Animation.Delay = a.delay
	}
	a.delay, a.hasFrame = a.defaultDelay, true
	clip := a.defaultClip
	if len(data) > 0 && data[0] != 0 {
		a.framing = int(data[0])
	}
	if len(data) > 6 {
		end := 1
		for end < len(data) && data[end] != 0 {
			end++
		}
		if end+5 < len(data) {
			flags, rest := data[end+1:end+5], data[end+5:]
			if flags[0] != 0 && len(rest) >= 4 {
				a.delay = a.time(binary.BigEndian.Uint32(rest))
				if flags[0] == 2 {
					a.defaultDelay = a.delay
				}
				rest = rest[4:]
			}
			if flags[1] != 0 && len(rest) >= 4 { // The longest time to wait has no use here.
				rest = rest[4:]
			}
			if flags[2] != 0 && len(rest) >= 17 {
				clip = readBox(a.oldClip, rest)
				if a.oldClip = clip; flags[2] == 2 {
					a.defaultClip = clip
				}
			}
		}
	}
	a.clip = clip.intersect(a.frame)
	if a.layered && a.framing == framingClearFrame && a.clip.width() > 0 && a.clip.height() > 0 {
		a.layer = &a.clip
	}
}

// define reads the chunk DEFI, which has the number, the visibility, the position and the clip of the next image.
func (a *animation) define(data []byte) error {
	if !a.layered {
		return nil // The header tells that the file has no such chunk.
	}
	if len(data) < 2 {
		return format.ErrCorrupt
	}
	if a.object = int(binary.BigEndian.Uint16(data)); a.object >= largestObjects {
		return fmt.Errorf("the object %d: %w", a.object, format.ErrUnsupported)
	}
	o := &a.objects[a.object]
	if o.frozen {
		return nil
	}
	o.exists = true
	if len(data) > 2 {
		o.invisible = data[2] != 0
	}
	if len(data) > 11 {
		o.x, o.y = signed(data[4:]), signed(data[8:])
	}
	if len(data) > 27 {
		o.clip = readBox(box{}, append([]byte{0}, data[12:28]...))
	}
	return nil
}

// moveObjects reads the chunks CLIP and MOVE. They change the clip or the position of the objects between two numbers.
//
// Parameters:
//   - data: the chunk with 4 bytes or more.
//   - clip: change the clip.
func (a *animation) moveObjects(data []byte, clip bool) {
	first, last := int(binary.BigEndian.Uint16(data)), int(binary.BigEndian.Uint16(data[2:]))
	data = data[4:]
	for i := first; i <= min(last, len(a.objects)-1); i++ {
		switch o := &a.objects[i]; {
		case !o.exists || o.frozen:
		case clip && len(data) >= 17:
			o.clip = readBox(o.clip, data)
		case !clip && len(data) >= 9:
			x, y := signed(data[1:]), signed(data[5:])
			if data[0] != 0 {
				x, y = x+o.x, y+o.y
			}
			o.x, o.y = x, y
		}
	}
}

// discard removes an object, if the file did not save it.
//
// Parameters:
//   - i: the number of the object. The object 0 stays.
func (a *animation) discard(i int) {
	if i > 0 && i < len(a.objects) && a.objects[i].exists && !a.objects[i].frozen {
		a.objects[i] = object{clip: a.objects[i].clip}
	}
}

// startLoop reads the chunk LOOP.
func (a *animation) startLoop(data []byte) {
	if len(data) < 5 {
		return
	}
	l := &a.loops[data[0]]
	l.active = true
	if l.left = signed(data[1:]); l.left <= 0 {
		a.skipped = int(data[0]) // ImageMagick reads the images one time.
		return
	}
	l.start = *a.Source
}

// endLoop goes back to the start of a loop, if it is not complete.
//
// Parameters:
//   - level: the number of the loop.
func (a *animation) endLoop(level byte) {
	l := &a.loops[level]
	switch {
	case a.skipped == int(level):
		a.skipped, l.active = -1, false
	case a.skipped >= 0 || !l.active:
	default:
		if l.left--; l.left > 0 {
			*a.Source = l.start
		} else {
			l.active = false
		}
	}
}

// setLayer adds a layer with the color of the background and without a delay.
//
// Parameters:
//   - area: the area of the layer.
func (a *animation) setLayer(area box) { a.layer = &area }

// addLayer makes an image from the layer.
func (a *animation) addLayer() error {
	m, err := a.o.NewImage(a.layer.width(), a.layer.height(), raster.SRGB)
	if err != nil {
		return err
	}
	for i := 0; i < len(m.Pix); i += 3 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2] = a.background.Red, a.background.Green, a.background.Blue
	}
	m.Background, m.Interlace = a.background, raster.InterlaceNone
	m.Page = raster.Page{Width: m.Width(), Height: m.Height(), X: a.layer.left, Y: a.layer.top}
	a.images = append(a.images, m)
	return nil
}

// image reads an image. The file is at the start of its header.
func (a *animation) image() error {
	start := *a.Source
	h, err := readChunk(a.Source, true)
	if err != nil {
		return err
	}
	if len(h.data) < 8 {
		return format.ErrCorrupt
	}
	*a.Source = start
	o := &a.objects[a.object]
	if o.exists = true; o.invisible {
		return a.skipImage()
	}
	// ImageMagick adds a layer behind all images if the first image does not fill the page.
	small := signed(h.data) < a.page.Width || signed(h.data[4:]) < a.page.Height
	if a.layered && len(a.images) == 0 && (small || a.clip != a.frame) {
		a.setLayer(a.frame)
	}
	if a.layered && a.framing == framingClearImage && a.hasFrame && a.clip.width() > 0 && a.clip.height() > 0 &&
		(a.simplicity == 0 || a.simplicity&simplicityTransparency != 0) {
		a.setLayer(a.clip)
	}
	a.page.X, a.page.Y = o.x, o.y
	d := newDecoder(a.o)
	d.shared = &a.shared
	d.defaultBackground = raster.White
	if a.layer != nil {
		d.defaultBackground, a.layer = a.background, nil
	}
	m, err := d.decode(a.Source)
	if err != nil {
		return err
	}
	if m, err = a.magnify(a.o, m); err != nil {
		return err
	}
	if m, err = a.cut(m, o); err != nil {
		return err
	}
	a.images = append(a.images, m)
	m.Animation.Iterations = int(int32(a.repetitions))
	if a.framing == framingKeep || a.framing == framingClearImage {
		m.Animation.Delay, a.delay = a.delay, a.defaultDelay
	}
	if m.Animation.Dispose = raster.DisposeNone; a.framing == framingClearImage {
		m.Animation.Dispose = raster.DisposeBackground
	}
	return nil
}

// cut keeps only the visible part of an image. If there is none, the result is one transparent pixel, because each image needs a
// layer.
//
// Parameters:
//   - m: the image.
//   - o: the object with its position and its clip.
func (a *animation) cut(m *raster.Image, o *object) (*raster.Image, error) {
	full := box{o.x, o.x + m.Width(), o.y, o.y + m.Height()}
	area := full.intersect(a.clip).intersect(a.frame).intersect(o.clip)
	if area == full {
		return m, nil
	}
	visible := area.width() > 0 && area.height() > 0
	if !visible {
		area = box{o.x, o.x + 1, o.y, o.y + 1}
		var err error
		if m, err = m.Direct(true, false); err != nil {
			return nil, err
		}
	}
	result, err := m.NewLike(area.width(), area.height())
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for y := range result.Height() {
		copy(result.Row(y), m.Row(area.top - o.y + y)[(area.left-o.x)*n:])
	}
	result.Page.X, result.Page.Y = area.left, area.top
	if !visible {
		result.Page.X, result.Page.Y = 0, 0
		result.Pix[result.Offset(raster.Alpha)] = 0
	}
	return result, nil
}

// finish returns the images of the animation. If the file has layers, it combines them.
func (a *animation) finish() ([]*raster.Image, error) {
	if len(a.images) == 0 {
		if !a.layered {
			return nil, fmt.Errorf("there is no visible image: %w", format.ErrCorrupt)
		}
		a.setLayer(a.frame)
	}
	if a.layer != nil {
		if err := a.addLayer(); err != nil {
			return nil, err
		}
	}
	last := len(a.images) - 1
	a.images[last].Animation.Iterations = int(int32(a.repetitions))
	delay := int(min(a.finalDelay, math.MaxInt32))
	if a.ticks != 0 {
		delay = a.time(a.finalDelay)
	}
	longest := 0 // The delay of the last image that has one.
	for _, m := range a.images[:last] {
		if m.Animation.Delay != 0 {
			longest = m.Animation.Delay
		}
	}
	a.images[last].Animation.Delay = max(delay, longest)
	images := a.images
	if a.layered && len(images) > 1 {
		if err := a.o.Reserve(len(images), a.page.Width, a.page.Height, 4); err != nil {
			return nil, err
		}
		combined, err := layers.Coalesce(images)
		if err != nil {
			return nil, err
		}
		images = nil
		for i, m := range combined { // A layer without a delay is only a part of the next image.
			if m.Animation.Delay != 0 || i == last {
				images = append(images, m)
			}
		}
	}
	images[len(images)-1].Animation.Dispose = raster.DisposeBackground
	return images, nil
}

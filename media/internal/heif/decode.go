// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from image_item.cc, grid.cc, overlay.cc and iden.cc in libheif 1.23.7.

package heif

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"sync"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// These limits prevent small files that need much time.
const (
	maxOverlays        = 3 // The highest number of layouts of the type "iovl" that contain each other.
	maxOverlayImages   = 5
	maxTransformations = 32
	maxDecodes         = 2 * maxItems
	pixelFactor        = 2           // An image can be decoded two times on average.
	pixelBase          = 2048 * 2048 // The limit for the pixels is not lower than this number.
)

// layout has the positions of the images from which a different image is made.
type layout struct {
	width, height int
	columns, rows int       // Only for a grid.
	background    [3]uint16 // Only for an overlay, as are the offsets.
	offsets       [][2]int
}

// readLayout reads the positions of the images.
//
// Parameters:
//   - kind: the type of the item.
//   - data: the data of the item.
//   - count: the number of images.
func readLayout(kind string, data []byte, count int) (layout, error) {
	r, l := &reader{data: data}, layout{}
	if version := r.u8(); version != 0 {
		return l, unsupported("version %d of the item type %q", version, kind)
	}
	wide := 2 + 2*int(r.u8()&1)
	if kind == "grid" {
		l.rows, l.columns = int(r.u8())+1, int(r.u8())+1
		if l.rows*l.columns != count && !r.short {
			return l, corrupt("the grid needs %d images, but it has %d", l.rows*l.columns, count)
		}
	} else {
		if count == 0 {
			return l, corrupt("the overlay has no images")
		}
		if count > maxOverlayImages {
			return l, tooLarge("the overlay has more than %d images", maxOverlayImages)
		}
		for i := range l.background {
			l.background[i] = r.u16()
		}
		r.u16()
	}
	l.width, l.height = int(r.uint(wide)), int(r.uint(wide))
	if kind == "grid" {
		return l, r.check(kind)
	}
	if !r.short && (l.width == 0 || l.height == 0) {
		return l, corrupt("the overlay has no pixels")
	}
	signed := func() int {
		if wide == 2 {
			return int(int16(r.u16()))
		}
		return int(int32(r.u32()))
	}
	for range count {
		l.offsets = append(l.offsets, [2]int{signed(), signed()})
	}
	return l, r.check(kind)
}

// budget counts the work for one image of the user.
type budget struct {
	sync.Mutex
	decodes, distinct, used int
	items                   map[uint32]int // The number of pixels of each item.
}

// add counts the work for one item. It returns an error if the file repeats the same images too often.
//
// Parameters:
//   - item: the item.
//   - pixels: the number of its pixels.
func (b *budget) add(item *Item, pixels int) error {
	b.Lock()
	defer b.Unlock()
	if more := pixels - b.items[item.id]; more > 0 {
		b.distinct += more
		b.items[item.id] = pixels
	}
	b.decodes++
	b.used += pixels
	if b.decodes > maxDecodes || b.used > max(b.distinct, pixelBase)*pixelFactor {
		return tooLarge("the file uses the same images too often")
	}
	return nil
}

// visit is one step on the way from the image of the user to an image with data.
type visit struct {
	parent          *visit
	item            *Item
	overlays, turns int
	budget          *budget
	original        bool // Ignore the transformations.
	threads         int  // The number of processors for a decoder, or 0 for all.
}

// next returns the step to a different item. It returns an error if the item is already on the way.
func (v *visit) next(item *Item) (*visit, error) {
	for i := v; i != nil; i = i.parent {
		if i.item == item {
			return nil, corrupt("the item %d refers to itself", item.id)
		}
	}
	result := *v
	result.parent, result.item = v, item
	return &result, nil
}

// Decode returns the pixels of the image.
//
// Parameters:
//   - original: ignore the transformations.
func (item *Item) Decode(original bool) (*Picture, error) {
	if item.file.HasBrand("miaf") {
		if err := item.checkOrder(rankOverlay, false, 0); err != nil {
			return nil, err
		}
	}
	return (&visit{item: item, original: original, budget: &budget{items: map[uint32]int{}}}).decode()
}

// These are the ranks of the images in a file with the brand "miaf". An image can use only images with a lower rank.
const (
	rankCoded = iota
	rankGrid
	rankOverlay
)

// checkOrder makes sure that the images refer to each other in the order that the brand "miaf" permits.
//
// Parameters:
//   - highest: the highest permitted rank.
//   - copied: the image that refers to this one is only a copy.
//   - depth: the number of images on the way.
func (item *Item) checkOrder(highest int, copied bool, depth int) error {
	rank := rankCoded
	switch item.kind {
	case "iden":
		rank = highest
		if copied {
			return corrupt("the item %d is a copy of a copy", item.id)
		}
	case "grid":
		rank = rankGrid
	case "iovl":
		rank = rankOverlay
	}
	if rank > highest || depth > maxTransformations {
		return corrupt("the item %d is made from other images in an order that is not permitted", item.id)
	}
	if item.kind != "iden" {
		rank--
	}
	for i, id := range item.inputs {
		if input := item.file.item(id); input != nil && !slices.Contains(item.inputs[:i], id) {
			if err := input.checkOrder(rank, item.kind == "iden", depth+1); err != nil {
				return err
			}
		}
	}
	if item.alpha != nil {
		return item.alpha.checkOrder(rankOverlay, false, depth+1)
	}
	return nil
}

// decode returns the pixels of the item of this step.
func (v *visit) decode() (*Picture, error) {
	item := v.item
	if item.err != nil {
		return nil, item.err
	}
	width, height := item.StoredWidth, item.StoredHeight
	if item.layout.width > 0 {
		width, height = item.layout.width, item.layout.height
	}
	if err := item.file.fits(width, height); err != nil {
		return nil, err
	}
	if err := v.budget.add(item, width*height); err != nil {
		return nil, err
	}
	p, err := v.decodeKind()
	if err != nil {
		return nil, err
	}
	if item.StoredWidth > 0 && (p.Width != item.StoredWidth || p.Height != item.StoredHeight) {
		return nil, corrupt("the image has %d×%d pixels, but the file gives the size %d×%d", p.Width, p.Height, item.StoredWidth,
			item.StoredHeight)
	}
	if c := item.config; c != nil && (p.Color[0].Bits != c.luma || len(p.Color) > 1 && p.Color[1].Bits != c.chroma) {
		return nil, corrupt("the image does not have the number of bits that the file gives")
	}
	if p, err = v.transform(p); err != nil {
		return nil, err
	}
	if item.alpha != nil {
		if p, err = v.addAlpha(p); err != nil {
			return nil, err
		}
	}
	if item.Color != nil && item.Color.IsKnown() {
		p.meaning = *item.Color
	}
	return p, nil
}

// decodeKind returns the pixels of an image before the transformations.
func (v *visit) decodeKind() (*Picture, error) {
	switch v.item.kind {
	case "grid":
		return v.decodeGrid()
	case "iovl":
		return v.decodeOverlay()
	case "iden":
		if len(v.item.inputs) != 1 {
			return nil, corrupt("the item %d must be a copy of one image", v.item.id)
		}
		return v.decodeInput(0)
	}
	data, err := v.item.file.readItemData(v.item)
	if err != nil {
		return nil, err
	}
	return decodeStill(v.item.config, data, v.threads)
}

// decodeInput decodes one of the images from which the image is made.
//
// Parameters:
//   - i: the index of the image.
func (v *visit) decodeInput(i int) (*Picture, error) {
	input := v.item.file.item(v.item.inputs[i])
	if input == nil || !input.isImage() {
		return nil, corrupt("the item %d uses an image that is not there", v.item.id)
	}
	next, err := v.next(input)
	if err != nil {
		return nil, err
	}
	return next.decode()
}

// transform applies the transformations of the item. A picture can use the same samples as a picture of a different item, thus the
// result is a new picture.
//
// Parameters:
//   - p: the picture.
func (v *visit) transform(p *Picture) (*Picture, error) {
	if _, found := property[scaling](v.item); found && !v.original {
		return nil, unsupported("the property \"iscl\"")
	}
	result := *p
	p = &result
	turned, mirrored, cropped := false, false, false
	// once returns an error if there is more than one transformation of the same type.
	once := func(seen *bool) error {
		if v.turns++; *seen {
			return corrupt("the item %d has two transformations of the same type", v.item.id)
		}
		if *seen = true; v.turns > maxTransformations {
			return tooLarge("the image has more than %d transformations", maxTransformations)
		}
		return nil
	}
	for _, t := range v.item.Transformations() {
		var err error
		switch t := t.(type) {
		case Rotation:
			if err = once(&turned); err == nil && !v.original {
				p, err = p.rotate(t)
			}
		case Mirror:
			if err = once(&mirrored); err == nil && !v.original {
				p, err = p.mirror(t)
			}
		case Aperture:
			if err = once(&cropped); err == nil && !v.original {
				p, err = p.crop(t.Bounds(p.Width, p.Height))
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// addAlpha decodes the image with the alpha channel, and adds it to the picture.
//
// Parameters:
//   - p: the picture.
func (v *visit) addAlpha(p *Picture) (*Picture, error) {
	next, err := v.next(v.item.alpha)
	if err != nil {
		return nil, err
	}
	alpha, err := next.decode()
	if err != nil {
		return nil, err
	}
	return p.withAlpha(alpha), nil
}

// withAlpha returns a picture that has the brightness of a different picture as its alpha channel.
//
// Parameters:
//   - alpha: the other picture. It can have a different size.
func (p *Picture) withAlpha(alpha *Picture) *Picture {
	result, plane := *p, alpha.Color[0]
	if alpha.Width != p.Width || alpha.Height != p.Height {
		plane = plane.scaled(p.Width, p.Height)
	}
	result.Alpha = plane
	return &result
}

// decodeGrid returns a picture that is made from tiles with the same size. A damaged tile stays black, as in libheif.
func (v *visit) decodeGrid() (*Picture, error) {
	item, l := v.item, v.item.layout
	width, height := 0, 0
	for i, id := range item.inputs {
		tile := item.file.item(id)
		if tile == nil || !tile.isImage() {
			return nil, corrupt("the item %d uses an image that is not there", item.id)
		}
		if tile.err != nil {
			if i == 0 {
				return nil, tile.err
			}
			continue
		}
		if tile.Width*l.columns < l.width || tile.Height*l.rows < l.height {
			return nil, corrupt("the tiles of the item %d do not fill the image", item.id)
		}
		if i == 0 {
			width, height = tile.Width, tile.Height
		} else if tile.Width != width || tile.Height != height {
			return nil, corrupt("the tiles of the item %d have different sizes", item.id)
		}
	}
	step := *v
	step.threads = 1 // The tiles use all processors together.
	tiles, failures := make([]*Picture, len(item.inputs)), make([]error, len(item.inputs))
	parallel.Tasks(len(tiles), func(i int) {
		if i%l.columns*width < l.width && i/l.columns*height < l.height {
			tiles[i], failures[i] = step.decodeInput(i)
		}
	})
	var canvas *Picture
	for i, tile := range tiles {
		switch {
		case errors.Is(failures[i], format.ErrLimit):
			return nil, failures[i]
		case tile == nil:
			continue
		case canvas == nil:
			canvas = newCanvas(tile, l.width, l.height)
		}
		if err := canvas.paste(tile, i%l.columns*width, i/l.columns*height); err != nil {
			return nil, err
		}
		tiles[i] = nil
	}
	if canvas == nil {
		return nil, cmp.Or(cmp.Or(failures...), corrupt("the item %d has no pixels", item.id))
	}
	return canvas, nil
}

// newCanvas returns a picture for the tiles of a grid. It is black, but the alpha channel is opaque.
//
// Parameters:
//   - tile: a tile, which gives the type of the picture.
//   - width, height: the size of the result.
func newCanvas(tile *Picture, width, height int) *Picture {
	return tile.change(width, height, func(plane *Plane, shiftX, shiftY int) *Plane {
		result := newPlane((width+shiftX)>>shiftX, (height+shiftY)>>shiftY, plane.Bits)
		if plane == tile.Alpha {
			result.fill(plane.top())
		}
		return result
	})
}

// paste copies a tile to the picture. It returns an error if the tile has a different type.
//
// Parameters:
//   - tile: the tile.
//   - x, y: the position.
func (p *Picture) paste(tile *Picture, x, y int) error {
	to, from := p.planes(), tile.planes()
	if tile.model != p.model || tile.shiftX != p.shiftX || tile.shiftY != p.shiftY || len(to) != len(from) {
		return corrupt("the tiles of a grid have different types")
	}
	for i, plane := range to {
		if plane.Bits != from[i].Bits {
			return corrupt("the tiles of a grid have different numbers of bits")
		}
		shiftX, shiftY := 0, 0
		if i > 0 && plane != p.Alpha {
			shiftX, shiftY = p.shiftX, p.shiftY
		}
		plane.paste(from[i], x>>shiftX, y>>shiftY)
	}
	return nil
}

// decodeOverlay returns a picture that is made from images at different positions.
func (v *visit) decodeOverlay() (*Picture, error) {
	if v.overlays++; v.overlays > maxOverlays {
		return nil, tooLarge("more than %d overlays contain each other", maxOverlays)
	}
	l, bits := v.item.layout, max(v.item.Bits(), 8)
	canvas := &Picture{Width: l.width, Height: l.height, model: rgb, meaning: Color{2, 2, 2, true}}
	for _, value := range l.background {
		canvas.Color = append(canvas.Color, newPlane(l.width, l.height, bits).fill(value>>(16-bits)))
	}
	for i := range v.item.inputs {
		image, err := v.decodeInput(i)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(image.planes(), func(p *Plane) bool { return p.Bits > bits }) {
			return nil, unsupported("an overlay whose first image has fewer bits than a different one")
		}
		if image, err = image.RGB(Options{}); err != nil {
			return nil, err
		}
		alpha := image.Alpha.withBits(bits)
		for c, plane := range canvas.Color {
			plane.blend(image.Color[c].withBits(bits), alpha, l.offsets[i][0], l.offsets[i][1])
		}
	}
	return canvas, nil
}

// blend puts a different plane on the plane.
//
// Parameters:
//   - part: the other plane.
//   - alpha: the opacity of the other plane, or nil if it is opaque.
//   - x, y: the position. It can be negative.
func (p *Plane) blend(part, alpha *Plane, x, y int) {
	top := uint32(p.top())
	first, last := max(0, -x), min(part.Width, p.Width-x)
	if first >= last || x == math.MinInt32 || y == math.MinInt32 {
		return
	}
	for i := max(0, -y); i < min(part.Height, p.Height-y); i++ {
		to, from := p.Row(y + i)[first+x:last+x], part.Row(i)[first:last]
		if alpha == nil {
			copy(to, from)
			continue
		}
		for j, a := range alpha.Row(i)[first:last] {
			to[j] = uint16((uint32(from[j])*uint32(a) + uint32(to[j])*(top-uint32(a))) / top)
		}
	}
}

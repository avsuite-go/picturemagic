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

// Changed: ported to Go from MagickCore/layer.c in ImageMagick 7.1.2-39.

package layers

import (
	"errors"

	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors of [Optimize].
var (
	ErrSize = errors.New("images are not the same size")
	ErrPage = errors.New("image pages are not coalesced")
)

// step is one image in the plan for an optimized animation.
type step struct {
	area    box
	dispose raster.Dispose
	source  int  // The position of the image in the input.
	repeat  bool // The next step shows the same image again. This step has no time.
	drop    bool // The step is not in the result. The next step gets its time.
}

// planner finds the [raster.Dispose] with the smallest areas for each pair of images.
type planner struct {
	images []*raster.Image
	fuzz   float64
	add    bool // The function can add and remove images.
	steps  []step
	behind *raster.Image // The pixels behind the last image, for [raster.DisposePrevious].
}

// Optimize cuts the images of an animation to the areas that change, and sets their [raster.Dispose]. The input must have full images,
// for example from [Coalesce].
//
// Parameters:
//   - images: the images in their order. They do not change.
//   - fuzz: the distance between two colors that are the same, from 0 to [raster.Max].
//   - add: the function can also show an image two times to clear pixels, and remove an image without a change.
func Optimize(images []*raster.Image, fuzz float64, add bool) ([]Part, error) {
	if len(images) == 0 {
		return nil, nil
	}
	first := images[0]
	for _, m := range images {
		if m.Width() != first.Width() || m.Height() != first.Height() {
			return nil, ErrSize
		}
		if m.Page.X != 0 || m.Page.Y != 0 || m.Page != first.Page {
			return nil, ErrPage
		}
	}
	behind, err := blank(first, first.Width(), first.Height(), true)
	if err != nil {
		return nil, err
	}
	p := planner{images: images, fuzz: fuzz, add: add, behind: behind}
	p.steps = []step{{area: changes(behind, first, AnyChange, fuzz), dispose: raster.DisposeNone}}
	for i := 1; i < len(images); i++ {
		if err := p.next(i); err != nil {
			return nil, err
		}
	}
	return p.results()
}

// next adds the steps for an image, and selects the disposal of the image before it.
//
// Parameters:
//   - i: the position of the image. It is not 0.
func (p *planner) next(i int) error {
	before, now := p.images[i-1], p.images[i]
	last := &p.steps[len(p.steps)-1]
	last.dispose = raster.DisposeNone
	area := changes(before, now, AnyChange, p.fuzz)
	if area == nowhere {
		if p.add && len(p.steps) > 1 {
			last.drop = true
			p.steps = append(p.steps, step{area: last.area, dispose: raster.DisposeNone, source: i})
			return nil
		}
		p.behind = before
		p.steps = append(p.steps, step{area: area, dispose: raster.DisposeNone, source: i})
		return nil
	}

	// An image on top of other pixels cannot make a pixel transparent. A disposal that needs this is not correct.
	wrong := becomesTransparent(before, now, area)
	behind := before
	try := changes(p.behind, now, AnyChange, p.fuzz)
	bad := becomesTransparent(p.behind, now, try)
	if (wrong && !bad) || try.size() < area.size() {
		area, wrong, last.dispose, behind = try, bad, raster.DisposePrevious, p.behind
	}
	extra := box{} // The area of the repeated image.
	if p.add {
		hole := changes(before, now, ClearChange, p.fuzz)
		repeated, err := cleared(before, hole)
		if err != nil {
			return err
		}
		try := changes(repeated, now, AnyChange, p.fuzz)
		if wrong || hole.size()+try.size() < area.size() {
			area, wrong, last.repeat, extra, behind = try, false, true, hole, repeated
		}
	}
	base, try, background, err := p.background(before, now, last.area)
	if err != nil {
		return err
	}
	if wrong || base.size()+try.size() < last.area.size()+extra.size()+area.size() {
		last.area, last.dispose, last.repeat = base, raster.DisposeBackground, false
		area, behind = try, background
	}

	p.behind = behind
	if last.repeat {
		last.dispose = raster.DisposeNone
		p.steps = append(p.steps, step{area: extra, dispose: raster.DisposeBackground, source: i - 1})
	}
	dispose := p.steps[len(p.steps)-1].dispose
	p.steps = append(p.steps, step{area: area, dispose: dispose, source: i})
	return nil
}

// background calculates the areas for [raster.DisposeBackground].
//
// Parameters:
//   - before, now: the images.
//   - base: the area of the first image. The result is larger if this is necessary to clear more pixels.
//
// It returns the areas of the two images, and the pixels between them.
func (p *planner) background(before, now *raster.Image, base box) (larger, area box, behind *raster.Image, err error) {
	if behind, err = cleared(before, base); err != nil {
		return base, area, nil, err
	}
	area = changes(behind, now, AnyChange, p.fuzz)
	if !becomesTransparent(behind, now, area) {
		return base, area, behind, nil
	}
	base = base.union(changes(before, now, ClearChange, p.fuzz))
	if behind, err = cleared(behind, base); err != nil {
		return base, area, nil, err
	}
	return base, changes(behind, now, OverlayChange, p.fuzz), behind, nil
}

// results makes the images from the steps.
func (p *planner) results() ([]Part, error) {
	var results []Part
	time, waiting := 0, false // The time of the steps that are not in the result.
	first := 0                // The first image of a group of equal images.
	for _, s := range p.steps {
		m := p.images[s.source]
		if !waiting {
			first = s.source
		}
		if s.drop {
			time, waiting = time+milliseconds(m.Animation), true
			continue
		}
		part, err := cut(p.images[first], s.area)
		if err != nil {
			return nil, err
		}
		if waiting {
			part.Animation.Delay, part.Animation.Ticks = ticks(time + milliseconds(m.Animation))
			time, waiting = 0, false
		}
		if part.Animation.Dispose = s.dispose; s.repeat {
			part.Animation.Delay = 0
		}
		results = append(results, Part{part, first})
	}
	return results, nil
}

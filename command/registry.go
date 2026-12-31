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

package command

import (
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// Call is one option on the command line, with its arguments.
type Call struct {
	*Session
	Option *Option
	Args   []string // The arguments. The percent escapes already have their values.
}

// Plus tells if the option has the sign "+". This sign usually removes a setting, or selects the usual values.
func (c *Call) Plus() bool { return strings.HasPrefix(c.Option.Name, "+") }

// Arg returns the first argument, or an empty text if the option has no arguments.
func (c *Call) Arg() string {
	if len(c.Args) == 0 {
		return ""
	}
	return c.Args[0]
}

// Handler has the functions that do an option. An option uses the functions that agree with its flags. For example, "-depth" is a
// setting and also changes each image. A function can show a problem with [Session.Warn] and continue. An error stops the program.
type Handler struct {
	Set   func(c *Call) error                                  // Changes a setting.
	Run   func(c *Call) error                                  // Operates also without images.
	Image func(c *Call, p *Picture) ([]*Picture, error)        // Returns the images that replace one image.
	List  func(c *Call, images []*Picture) ([]*Picture, error) // Returns the new list of images.
}

// handlers has the registered functions. The keys are the names of the options without a sign.
var handlers = map[string]*Handler{}

// Register adds the functions for an option. Two packages can add different functions for the same option. The function panics if
// an option is not known or if a function is already there, because this is an error in the program.
//
// Parameters:
//   - name: the name without its sign, such as "resize". The functions operate for "-" and "+", if the option has both.
//   - h: the functions.
func Register(name string, h Handler) {
	if FindOption("-"+name) == nil && FindOption("+"+name) == nil && FindOption(name) == nil {
		panic("command: there is no option " + name)
	}
	old := handlers[name]
	if old == nil {
		old = &Handler{}
		handlers[name] = old
	}
	twice := h.Set != nil && old.Set != nil || h.Run != nil && old.Run != nil || h.Image != nil && old.Image != nil ||
		h.List != nil && old.List != nil
	if twice {
		panic("command: the option " + name + " is registered two times")
	}
	if h.Set != nil {
		old.Set = h.Set
	}
	if h.Run != nil {
		old.Run = h.Run
	}
	if h.Image != nil {
		old.Image = h.Image
	}
	if h.List != nil {
		old.List = h.List
	}
}

// Single makes the function [Handler.Image] for an operation that replaces an image with one image. If the image has a write mask,
// the function protects the pixels of the mask. Refer to [raster.Image.Protect].
//
// Parameters:
//   - operation: the function that returns the new image. It must not change the samples of its input. If the image is there
//     together with an error, the program shows the error and continues.
func Single(operation func(c *Call, p *Picture) (*raster.Image, error)) func(*Call, *Picture) ([]*Picture, error) {
	return replace(operation, func(m *raster.Image, p *Picture) (*raster.Image, error) { return m.Protect(p.Image, p.Selection) })
}

// Fresh is the same as [Single] for an operation that puts the pixels at new places. The new image has no masks, because they do not
// agree with the new places.
func Fresh(operation func(c *Call, p *Picture) (*raster.Image, error)) func(*Call, *Picture) ([]*Picture, error) {
	return replace(operation, func(m *raster.Image, _ *Picture) (*raster.Image, error) { return m.SetMasks(nil, nil), nil })
}

// replace makes the function [Handler.Image] for an operation.
//
// Parameters:
//   - operation: refer to [Single].
//   - finish: changes the masks of a new image.
func replace(operation func(c *Call, p *Picture) (*raster.Image, error),
	finish func(m *raster.Image, p *Picture) (*raster.Image, error)) func(*Call, *Picture) ([]*Picture, error) {
	return func(c *Call, p *Picture) ([]*Picture, error) {
		m, err := operation(c, p)
		if m == nil {
			return nil, err
		}
		c.Warn(err)
		if m != p.Image {
			if m, err = finish(m, p); err != nil {
				return nil, err
			}
		}
		return []*Picture{p.With(m)}, nil
	}
}

// handler returns the functions for an option.
func (o *Option) handler() Handler {
	name := o.Name
	if len(name) > 1 {
		name = strings.TrimLeft(name[:1], "+-") + name[1:]
	}
	if h := handlers[strings.ToLower(name)]; h != nil {
		return *h
	}
	return Handler{}
}

// Supported tells if the port has all functions for the option.
func (o *Option) Supported() bool {
	if o.Flags&(Special|Removed) != 0 {
		return true // [Session.Run] and [Session.Script] do such an option without a [Handler]. A removed option gives only an error.
	}
	h := o.handler()
	for _, part := range []struct {
		flag  Flags
		there bool
	}{{Setting, h.Set != nil}, {Global, h.Run != nil}, {Each, h.Image != nil}, {List, h.List != nil}} {
		if o.Flags&part.flag != 0 && !part.there {
			return false
		}
	}
	return o.Flags&(Setting|Global|Each|List) != 0 && o.Flags&Other == 0
}

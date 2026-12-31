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

// Package thorvg draws the images of Lottie animations.
//
// It contains the library ThorVG 1.1.4 as a WebAssembly module. The module is from github.com/ggstaxx/gglottie. Refer to
// media/lottie/DETAILS.md.
package thorvg

import (
	"context"
	_ "embed" // For the module.
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/avsuite-go/picturemagic/media/internal/wasm"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

//go:embed thorvg.wasm
var code []byte

// ErrAnimation tells that ThorVG does not accept an animation.
var ErrAnimation = errors.New("the animation is not correct")

// maxTime is the largest time for an animation with scripts, because a script can have no end.
const maxTime = 5 * time.Minute

// The second machine can stop a script, but it is slower.
var (
	usual   = sync.OnceValues(func() (*wasm.Machine, error) { return newMachine(false) })
	stopped = sync.OnceValues(func() (*wasm.Machine, error) { return newMachine(true) })
)

// newMachine compiles the module.
//
// Parameters:
//   - stops: the machine can stop an instance.
func newMachine(stops bool) (*wasm.Machine, error) {
	const features = api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling // Scripts use exceptions.
	m, err := wasm.New(wazero.NewRuntimeConfig().WithCoreFeatures(features).WithCloseOnContextDone(stops), code)
	if err != nil {
		return nil, err
	}
	// The module can write messages to files. These functions tell that there are no files.
	const badFile = 8
	host := m.NewHostModuleBuilder("wasi_snapshot_preview1")
	host.NewFunctionBuilder().WithFunc(func(uint32) uint32 { return badFile }).Export("fd_close")
	host.NewFunctionBuilder().WithFunc(func(uint32, uint64, uint32, uint32) uint32 { return badFile }).Export("fd_seek")
	host.NewFunctionBuilder().WithFunc(func(_, _, _, _ uint32) uint32 { return badFile }).Export("fd_write")
	_, err = host.Instantiate(context.Background())
	return m, err
}

// Animation is an open animation.
type Animation struct {
	Width, Height float64
	Frames        float64 // The number of images.
	Duration      float64 // In seconds.

	*wasm.Instance
	cancel                     context.CancelFunc
	animation, picture, canvas uint32
	pixels                     uint32 // The address of the pixels.
	columns, rows              int
}

// Open reads an animation. The caller must close it.
//
// Parameters:
//   - json: the animation in the format Lottie.
//   - scripts: the scripts in the animation can have an effect.
func Open(json []byte, scripts bool) (*Animation, error) {
	start, ctx, cancel := usual, context.Background(), context.CancelFunc(func() {})
	if scripts {
		start = stopped
		ctx, cancel = context.WithTimeout(ctx, maxTime)
	}
	m, err := start()
	if err != nil {
		cancel()
		return nil, err
	}
	instance, err := m.Start(ctx, wazero.NewModuleConfig().WithStartFunctions("_initialize"))
	if err != nil {
		cancel()
		return nil, err
	}
	a := &Animation{Instance: instance, cancel: cancel}
	a.check("tvg_engine_init", 0)
	a.animation = a.Call("tvg_lottie_animation_new")
	a.picture = a.Call("tvg_animation_get_picture", a.animation)
	a.check("tvg_picture_load_data", a.picture, a.Put(json), uint32(len(json)), a.Put([]byte("lottie+json")), 0, 0)
	values := a.Allocate(16)
	a.check("tvg_picture_get_size", a.picture, values, values+4)
	a.check("tvg_animation_get_total_frame", a.animation, values+8)
	a.check("tvg_animation_get_duration", a.animation, values+12)
	if a.Err != nil {
		a.Close()
		return nil, a.Err
	}
	a.Width, a.Height, a.Frames, a.Duration = a.Float(values), a.Float(values+4), a.Float(values+8), a.Float(values+12)
	return a, nil
}

// Close releases the memory of the animation.
func (a *Animation) Close() {
	a.Stop()
	a.cancel()
}

// check calls a function whose result tells if it was successful.
//
// Parameters:
//   - name: the name of the function.
//   - arguments: its arguments.
func (a *Animation) check(name string, arguments ...uint32) {
	if result := a.Call(name, arguments...); result != 0 && a.Err == nil {
		a.Err = fmt.Errorf("%w: %s gives the result %d", ErrAnimation, name, result)
	}
}

// Resize selects the size of the images.
//
// Parameters:
//   - columns, rows: the size in pixels.
func (a *Animation) Resize(columns, rows int) error {
	const (
		straight = 2 // The bytes are red, green, blue and alpha. The colors are not multiplied with alpha.
		redraw   = 1 // ThorVG draws all pixels of each image.
	)
	if columns <= 0 || rows <= 0 || columns > math.MaxInt32/4/rows {
		return wasm.ErrMemory
	}
	a.columns, a.rows = columns, rows
	width, height := uint32(columns), uint32(rows)
	a.check("tvg_picture_set_size", a.picture, math.Float32bits(float32(columns)), math.Float32bits(float32(rows)))
	a.canvas = a.Call("tvg_swcanvas_create", redraw)
	a.pixels = a.Allocate(4 * width * height)
	a.check("tvg_swcanvas_set_target", a.canvas, a.pixels, width, width, height, straight)
	a.check("tvg_canvas_add", a.canvas, a.picture)
	return a.Err
}

// Draw draws an image. The result has the bytes red, green, blue and alpha for each pixel, and is correct until the next call.
//
// Parameters:
//   - frame: the number of the image. It can have a fraction.
func (a *Animation) Draw(frame float64) ([]byte, error) {
	a.Call("tvg_animation_set_frame", a.animation, math.Float32bits(float32(frame))) // It gives an error if the frame is the same.
	a.check("tvg_canvas_update", a.canvas)
	a.check("tvg_canvas_draw", a.canvas, 1)
	a.check("tvg_canvas_sync", a.canvas)
	if a.Err != nil {
		return nil, a.Err
	}
	pixels, found := a.Memory().Read(a.pixels, uint32(4*a.columns*a.rows))
	if !found {
		return nil, wasm.ErrMemory
	}
	return pixels, nil
}

// Size returns the size of the images in pixels.
func (a *Animation) Size() (columns, rows int) { return a.columns, a.rows }

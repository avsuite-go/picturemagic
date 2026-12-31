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

// Package graphviz calculates the layout of diagrams in the language DOT.
//
// It contains Graphviz 12.1.2 as a WebAssembly module, which wazero runs. Thus the package needs no installed program and no cgo, and a
// diagram has no access to files or to the network. The module is from go-graphviz 0.2.10. Refer to media/dot/DETAILS.md.
package graphviz

import (
	"bytes"
	"context"
	_ "embed" // For the module.
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/avsuite-go/picturemagic/media/internal/wasm"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed graphviz.wasm
var code []byte

// ErrGraph tells that a diagram is not correct.
var ErrGraph = errors.New("the diagram is not correct")

// plugins has the names of the parts of Graphviz for the layouts and for the output.
var plugins = []string{"gvplugin_dot_layout_LTX_library", "gvplugin_neato_layout_LTX_library", "gvplugin_core_LTX_library"}

// The interpreter starts in a tenth of the time, but the compiled code is about 40 times as fast. A small diagram is ready before the
// compiler is.
var (
	interpreter = sync.OnceValues(func() (*wasm.Machine, error) { return newMachine(wazero.NewRuntimeConfigInterpreter()) })
	compiler    = sync.OnceValues(func() (*wasm.Machine, error) { return newMachine(wazero.NewRuntimeConfig()) })
)

// newMachine compiles the module.
//
// Parameters:
//   - config: selects the interpreter or the compiler.
func newMachine(config wazero.RuntimeConfig) (*wasm.Machine, error) {
	ctx := context.Background()
	m, err := wasm.New(config, code)
	if err != nil {
		return nil, err
	}
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, m); err != nil {
		return nil, err
	}
	// The module can call functions for plugins in Go. There are no such plugins, but the module needs all functions to start.
	const callbacks = "env"
	nothing := api.GoModuleFunc(func(_ context.Context, _ api.Module, stack []uint64) { clear(stack) })
	host := m.NewHostModuleBuilder(callbacks)
	for _, f := range m.Code.ImportedFunctions() {
		if from, name, _ := f.Import(); from == callbacks {
			host.NewFunctionBuilder().WithGoModuleFunction(nothing, f.ParamTypes(), f.ResultTypes()).Export(name)
		}
	}
	_, err = host.Instantiate(ctx)
	return m, err
}

// instance is a module with a diagram.
type instance struct{ *wasm.Instance }

// newContext prepares Graphviz with its plugins, and returns the address of its settings.
func (i instance) newContext() uint32 {
	const entry = 8 // The address of the name, and then the address of the plugin.
	list := i.Allocate(entry * uint32(len(plugins)+1))
	for j, name := range plugins {
		at, address := list+uint32(j)*entry, i.Put([]byte(name))
		if i.Err != nil {
			return 0
		}
		i.Memory().WriteUint32Le(at, address)
		i.Memory().WriteUint32Le(at+entry/2, uint32(i.ExportedGlobal(name).Get()))
	}
	return i.Call("gvContextPlugins", list, 0)
}

// SVG calculates the layout of a diagram, and returns the picture as an SVG file.
//
// Parameters:
//   - diagram: a text in the language DOT.
//   - engine: the method for the layout, such as "dot" or "neato".
//   - warn: gets the warnings of Graphviz. The value nil ignores them.
func SVG(diagram []byte, engine string, warn func(text string)) ([]byte, error) {
	const small = 1024
	start := interpreter
	if len(diagram) > small {
		start = compiler
	}
	m, err := start()
	if err != nil {
		return nil, err
	}
	var messages bytes.Buffer
	config := wazero.NewModuleConfig().WithStderr(&messages).WithStartFunctions("_initialize", "__wasm_call_ctors")
	module, err := m.Start(context.Background(), config)
	if err != nil {
		return nil, err
	}
	defer module.Stop()
	i := instance{module}
	settings := i.newContext()
	graph := i.Call("agmemread", i.Put(diagram))
	if i.Err == nil && graph == 0 {
		return nil, failure(messages.String())
	}
	if failed := i.Call("gvLayout", settings, graph, i.Put([]byte(engine))); i.Err == nil && failed != 0 {
		return nil, failure(messages.String())
	}
	result := i.Allocate(8)
	failed := i.Call("gvRenderData", settings, graph, i.Put([]byte("svg")), result, result+4)
	if i.Err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGraph, i.Err)
	}
	address, _ := i.Memory().ReadUint32Le(result)
	size, _ := i.Memory().ReadUint32Le(result + 4)
	picture, found := i.Memory().Read(address, size)
	if failed != 0 || !found || size == 0 {
		return nil, failure(messages.String())
	}
	if text := strings.TrimSpace(messages.String()); text != "" && warn != nil {
		warn(text)
	}
	return bytes.Clone(picture), nil
}

// failure returns an error with the message of Graphviz.
func failure(message string) error {
	return fmt.Errorf("%w: %s", ErrGraph, strings.Join(strings.Fields(message), " "))
}

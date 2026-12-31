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

// memoryPages is the largest memory for a diagram. A page has 64 KiB.
const memoryPages = 1 << 14

// machine is a compiled module that can calculate more than one layout at the same time.
type machine struct {
	wazero.Runtime
	module wazero.CompiledModule
}

// The interpreter starts in a tenth of the time, but the compiled code is about 40 times as fast. A small diagram is ready before the
// compiler is.
var (
	interpreter = sync.OnceValues(func() (*machine, error) { return newMachine(wazero.NewRuntimeConfigInterpreter()) })
	compiler    = sync.OnceValues(func() (*machine, error) { return newMachine(wazero.NewRuntimeConfig()) })
)

// newMachine compiles the module.
//
// Parameters:
//   - config: selects the interpreter or the compiler.
func newMachine(config wazero.RuntimeConfig) (*machine, error) {
	ctx := context.Background()
	m := &machine{Runtime: wazero.NewRuntimeWithConfig(ctx, config.WithMemoryLimitPages(memoryPages))}
	var err error
	if m.module, err = m.CompileModule(ctx, code); err != nil {
		return nil, err
	}
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, m); err != nil {
		return nil, err
	}
	// The module can call functions for plugins in Go. There are no such plugins, but the module needs all functions to start.
	const callbacks = "env"
	nothing := api.GoModuleFunc(func(_ context.Context, _ api.Module, stack []uint64) { clear(stack) })
	host := m.NewHostModuleBuilder(callbacks)
	for _, f := range m.module.ImportedFunctions() {
		if from, name, _ := f.Import(); from == callbacks {
			host.NewFunctionBuilder().WithGoModuleFunction(nothing, f.ParamTypes(), f.ResultTypes()).Export(name)
		}
	}
	_, err = host.Instantiate(ctx)
	return m, err
}

// instance is a module with its own memory. If a function fails, the other functions do nothing.
type instance struct {
	api.Module
	err error
}

// call calls a function of the module and returns its result.
//
// Parameters:
//   - name: the name of the function.
//   - arguments: numbers, or addresses in the memory of the module.
func (i *instance) call(name string, arguments ...uint32) uint32 {
	if i.err != nil {
		return 0
	}
	values := make([]uint64, len(arguments))
	for j, v := range arguments {
		values[j] = uint64(v)
	}
	result, err := i.ExportedFunction(name).Call(context.Background(), values...)
	if err != nil {
		i.err = fmt.Errorf("%s: %w", name, err)
		return 0
	}
	if len(result) == 0 {
		return 0
	}
	return uint32(result[0])
}

// allocate returns the address of new memory with the value 0.
func (i *instance) allocate(size uint32) uint32 {
	address := i.call("calloc", size, 1)
	if address == 0 && i.err == nil {
		i.err = errors.New("the diagram needs too much memory")
	}
	return address
}

// put copies a text to the memory of the module. The byte 0 comes after the text.
func (i *instance) put(text []byte) uint32 {
	address := i.allocate(uint32(len(text)) + 1)
	if i.err == nil {
		i.Memory().Write(address, text)
	}
	return address
}

// newContext prepares Graphviz with its plugins, and returns the address of its settings.
func (i *instance) newContext() uint32 {
	const entry = 8 // The address of the name, and then the address of the plugin.
	list := i.allocate(entry * uint32(len(plugins)+1))
	for j, name := range plugins {
		at, address := list+uint32(j)*entry, i.put([]byte(name))
		if i.err != nil {
			return 0
		}
		i.Memory().WriteUint32Le(at, address)
		i.Memory().WriteUint32Le(at+entry/2, uint32(i.ExportedGlobal(name).Get()))
	}
	return i.call("gvContextPlugins", list, 0)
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
	ctx := context.Background()
	var messages bytes.Buffer
	config := wazero.NewModuleConfig().WithName("").WithStderr(&messages).WithStartFunctions("_initialize", "__wasm_call_ctors")
	module, err := m.InstantiateModule(ctx, m.module, config)
	if err != nil {
		return nil, err
	}
	defer module.Close(ctx)
	i := &instance{Module: module}
	settings := i.newContext()
	graph := i.call("agmemread", i.put(diagram))
	if i.err == nil && graph == 0 {
		return nil, failure(messages.String())
	}
	if failed := i.call("gvLayout", settings, graph, i.put([]byte(engine))); i.err == nil && failed != 0 {
		return nil, failure(messages.String())
	}
	result := i.allocate(8)
	failed := i.call("gvRenderData", settings, graph, i.put([]byte("svg")), result, result+4)
	if i.err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGraph, i.err)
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

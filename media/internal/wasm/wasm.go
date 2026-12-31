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

// Package wasm runs libraries that are WebAssembly modules, with wazero. A library has no access to files or to the network.
package wasm

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// memoryPages is the largest memory for an instance. A page has 64 KiB.
const memoryPages = 1 << 14

// ErrMemory tells that an instance needs too much memory.
var ErrMemory = errors.New("the file needs too much memory")

// Machine is a compiled module. More than one instance of it can run at the same time.
type Machine struct {
	wazero.Runtime
	Code wazero.CompiledModule
}

// New compiles a module.
//
// Parameters:
//   - config: selects the interpreter or the compiler.
//   - code: the module.
func New(config wazero.RuntimeConfig, code []byte) (*Machine, error) {
	ctx := context.Background()
	m := &Machine{Runtime: wazero.NewRuntimeWithConfig(ctx, config.WithMemoryLimitPages(memoryPages))}
	var err error
	m.Code, err = m.CompileModule(ctx, code)
	return m, err
}

// Start makes an instance with its own memory.
//
// Parameters:
//   - ctx: can stop the instance, if the configuration of the machine permits this.
//   - config: the settings of the instance.
func (m *Machine) Start(ctx context.Context, config wazero.ModuleConfig) (*Instance, error) {
	module, err := m.InstantiateModule(ctx, m.Code, config.WithName(""))
	return &Instance{Module: module, ctx: ctx}, err
}

// Instance is a module with its own memory. If a function fails, the other functions do nothing.
type Instance struct {
	api.Module
	Err error // The first error.
	ctx context.Context
}

// Stop releases the memory.
func (i *Instance) Stop() { i.Close(context.Background()) }

// Call calls a function of the module and returns its result.
//
// Parameters:
//   - name: the name of the function.
//   - arguments: numbers, or addresses in the memory of the module.
func (i *Instance) Call(name string, arguments ...uint32) uint32 {
	if i.Err != nil {
		return 0
	}
	values := make([]uint64, len(arguments))
	for j, v := range arguments {
		values[j] = uint64(v)
	}
	result, err := i.ExportedFunction(name).Call(i.ctx, values...)
	if err != nil {
		i.Err = fmt.Errorf("%s: %w", name, err)
		return 0
	}
	if len(result) == 0 {
		return 0
	}
	return uint32(result[0])
}

// Allocate returns the address of new memory with the value 0.
func (i *Instance) Allocate(size uint32) uint32 {
	address := i.Call("malloc", size)
	if i.Err == nil && (address == 0 || !i.Memory().Write(address, make([]byte, size))) {
		i.Err = ErrMemory
	}
	return address
}

// Put copies a text to the memory of the module. The byte 0 comes after the text.
func (i *Instance) Put(text []byte) uint32 {
	if len(text) >= math.MaxInt32 {
		i.Err = ErrMemory
		return 0
	}
	address := i.Allocate(uint32(len(text)) + 1)
	if i.Err == nil {
		i.Memory().Write(address, text)
	}
	return address
}

// Float reads a number with 32 bits from the memory of the module.
func (i *Instance) Float(address uint32) float64 {
	v, _ := i.Memory().ReadFloat32Le(address)
	return float64(v)
}

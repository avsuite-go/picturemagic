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

// Package vec has vectors with four numbers for amd64, arm64 and WebAssembly. Thus one function operates on all of them.
//
// On amd64, a vector is one register with 256 bits. The other processors use two registers with 128 bits. The methods have the same
// names as in the package archsimd of Go. The package is empty if the build does not use GOEXPERIMENT=simd.
//
// All operations give the same bits as the usual Go operations. There is no fused operation, because its result is different.
//
// Each package that uses vec must have a blank import of simd/archsimd. Without it, the compiler does not inline the methods.
package vec

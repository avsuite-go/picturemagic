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

// Package parallel divides the work on an image between the processors.
package parallel

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// block is the number of rows that one goroutine takes at a time.
const block = 16

// Rows calls a function for all rows, in parallel. It returns when all calls are complete.
//
// Parameters:
//   - n: the number of rows.
//   - work: the function. It gets the first row, and the row after the last one. The calls must not write to the same memory.
func Rows(n int, work func(from, to int)) { divide(n, block, work) }

// Each calls a function for each part of some work, in parallel. It returns when all calls are complete. Use it for a small number
// of large parts, such as the tiles of a file.
//
// Parameters:
//   - n: the number of parts.
//   - work: the function. It gets the number of the part. The calls must not write to the same memory.
func Each(n int, work func(i int)) {
	divide(n, 1, func(from, to int) {
		for ; from < to; from++ {
			work(from)
		}
	})
}

// divide calls a function for groups of numbers, in parallel.
//
// Parameters:
//   - n: the number after the last one.
//   - size: the number of elements in a group.
//   - work: the function. It gets the first number of a group, and the number after the last one.
func divide(n, size int, work func(from, to int)) {
	workers := min(runtime.GOMAXPROCS(0), (n+size-1)/size)
	if workers <= 1 {
		work(0, n)
		return
	}
	var next atomic.Int64
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for {
				from := int(next.Add(int64(size))) - size
				if from >= n {
					return
				}
				work(from, min(from+size, n))
			}
		})
	}
	group.Wait()
}

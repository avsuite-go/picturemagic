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
func Rows(n int, work func(from, to int)) { split(n, block, work) }

// split calls a function for parts of a range, in parallel.
//
// Parameters:
//   - n: the size of the range.
//   - block: the size of a part.
//   - work: refer to [Rows].
func split(n, block int, work func(from, to int)) {
	workers := min(runtime.GOMAXPROCS(0), (n+block-1)/block)
	if workers <= 1 {
		for from := 0; from < n; from += block {
			work(from, min(from+block, n))
		}
		return
	}
	var next atomic.Int64
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for {
				from := int(next.Add(int64(block))) - block
				if from >= n {
					return
				}
				work(from, min(from+block, n))
			}
		})
	}
	group.Wait()
}

// Tasks calls a function for all numbers from 0, in parallel. It returns when all calls are complete. Use it for a small number of
// large tasks.
//
// Parameters:
//   - n: the number of tasks.
//   - work: the function. The calls must not write to the same memory.
func Tasks(n int, work func(task int)) {
	split(n, 1, func(from, _ int) { work(from) })
}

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

package main

import (
	"bytes"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// safeBuffer is a buffer that several command lines can use at the same time.
type safeBuffer struct {
	sync.Mutex
	bytes.Buffer
}

// Write adds data to the buffer.
func (b *safeBuffer) Write(data []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.Write(data)
}

// TestBenchmark makes sure that the command line operates again for each number of processors.
func TestBenchmark(t *testing.T) {
	for _, test := range []struct {
		args        string
		count, code int
	}{
		{"-bench 3 xc:red -format a -write info: null:", 3, 0},
		{"xc:red -format a -write info: -bench 4 -concurrent null:", 4, 0},
		{"-bench 3 -duration 1e-9 xc:red -format a -write info: null:", 0, 0},
		{"xc:red -bench 3 -format a -write info: -foo null:", -1, 11},
		{"xc:red -bench 3 -concurrent -foo null:", 0, 11},
	} {
		var out, message safeBuffer
		code, threads := run(strings.Fields(test.args), nil, &out, &message), runtime.GOMAXPROCS(0)
		want := test.count * threads
		if test.count < 0 { // The first error stops the work.
			want = 1
		}
		if got := strings.Count(out.String(), "a"); code != test.code || got != want {
			t.Errorf("%s: the code is %d, and the command line operated %d times", test.args, code, got)
		}
		if lines := strings.Count(message.String(), "Performance["); test.code == 0 && lines != threads {
			t.Errorf("%s: the messages are %q", test.args, message.String())
		}
	}
}

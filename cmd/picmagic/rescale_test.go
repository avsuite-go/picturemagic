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
	"strings"
	"testing"
)

// TestLiquidRescale examines the size of the result. The reference program does not have this option.
func TestLiquidRescale(t *testing.T) {
	for args, want := range map[string]string{
		"40x30!": "40x30", "50%": "50x40", "120x70!+0": "120x70", "100x60!+2+1": "100x60", "2x9!": "2x9", "80": "80x64",
	} {
		var out, message bytes.Buffer
		line := "-size 100x80 plasma:red-blue -liquid-rescale " + args + " -format %wx%h info:"
		if code := run(strings.Fields(line), nil, &out, &message); code != 0 || out.String() != want {
			t.Errorf("%s gives %d, %q, %q", args, code, &out, &message)
		}
	}
}

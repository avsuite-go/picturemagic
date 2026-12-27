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

import "strings"

// init adds command lines for Photo CD files. The number after the name selects the size of the image.
func init() {
	for _, line := range []string{
		"noise.ppm x.pcd", "noise.ppm -write x.pcd +delete x.pcd[1] out.ppm", "noise.ppm -write x.pcd +delete x.pcd[2] out.ppm", "noise.ppm -write x.pcd +delete -size 100x100 x.pcd out.ppm",
	} {
		lines = append(lines, strings.Fields(line))
	}
}

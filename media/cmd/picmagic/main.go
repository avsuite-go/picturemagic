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

// Command picmagic is the program of PictureMagic with the additional formats of the module media.
//
// Usage is the same as for the standard program.
package main

import (
	"os"

	"github.com/avsuite-go/picturemagic/command"
	_ "github.com/avsuite-go/picturemagic/command/operators"
	_ "github.com/avsuite-go/picturemagic/format/all"
	_ "github.com/avsuite-go/picturemagic/media/camera"
	_ "github.com/avsuite-go/picturemagic/media/djvu"
	_ "github.com/avsuite-go/picturemagic/media/dot"
	_ "github.com/avsuite-go/picturemagic/media/heic"
	_ "github.com/avsuite-go/picturemagic/media/lottie"
	_ "github.com/avsuite-go/picturemagic/media/pcl"
	_ "github.com/avsuite-go/picturemagic/media/pdf"
	_ "github.com/avsuite-go/picturemagic/media/ps"
	_ "github.com/avsuite-go/picturemagic/media/video"
	_ "github.com/avsuite-go/picturemagic/media/xps"
)

// main runs the program.
func main() { os.Exit(command.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

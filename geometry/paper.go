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

// Changed: ported to Go from MagickCore/geometry.c in ImageMagick 7.1.2-39.

package geometry

import (
	_ "embed"
	"iter"
	"strings"
)

// papers has one line for each paper size. The size is in points, thus 72 points are one inch.
//
//go:embed papers.txt
var papers string

// Papers returns the names of the paper sizes, and their sizes as geometry texts.
func Papers() iter.Seq2[string, string] {
	return func(yield func(name, size string) bool) {
		for line := range strings.Lines(papers) {
			name, size, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			if !yield(name, size) {
				return
			}
		}
	}
}

// Paper replaces the name of a paper size at the start of a text, such as in "a4+10+20". Other texts do not change.
func Paper(text string) string {
	for name, size := range Papers() {
		if len(text) < len(name) || !strings.EqualFold(text[:len(name)], name) {
			continue
		}
		text = size + text[len(name):]
		if !strings.Contains(text, ">") {
			text += ">"
		}
		break
	}
	return text
}

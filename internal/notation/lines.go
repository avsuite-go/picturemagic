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

// Changed: ported to Go from MagickCore/string.c in ImageMagick 7.1.2-39.

package notation

import (
	"fmt"
	"strings"
)

// Lines divides a text into its lines. If the text has control characters, the lines have the bytes as hexadecimal digits.
func Lines(text string) Texts {
	var lines Texts
	if !strings.ContainsFunc(text, func(c rune) bool { return c < ' ' && (c < '\t' || c > '\r') }) {
		for more := true; more; {
			end := strings.IndexAny(text, "\r\n")
			if more = end >= 0; !more {
				end = len(text)
			}
			lines = append(lines, Text(text[:end]))
			text = strings.TrimPrefix(text[end:], "\r")
			text = strings.TrimPrefix(text, "\n")
		}
		return lines
	}
	const size = 20 // The number of bytes in a line.
	for start := 0; start <= len(text); start += size {
		part := text[start:min(start+size, len(text))]
		var digits, letters strings.Builder
		for i := range size {
			if i < len(part) {
				fmt.Fprintf(&digits, "%02x", part[i])
				if part[i] < ' ' || part[i] > '~' {
					letters.WriteByte('-')
				} else {
					letters.WriteByte(part[i])
				}
			} else {
				digits.WriteString("  ")
			}
			if (i+1)%4 == 0 {
				digits.WriteByte(' ')
			}
		}
		lines = append(lines, Text(fmt.Sprintf("0x%08x: %s %s", start, &digits, &letters)))
	}
	return lines
}

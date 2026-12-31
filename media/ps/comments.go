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
// Changed: ported to Go from coders/ps.c and coders/ghostscript-private.h in ImageMagick 7.1.2-39.

package ps

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// comments has the information in the comments of a program.
type comments struct {
	box        [4]float64 // The left, lower, right and upper position of the area with the picture.
	properties raster.Properties
	profiles   map[string][]byte
}

// boxes has the names of the comments with a box. If the priority of a box is higher, it replaces a different one.
var boxes = []struct {
	name     string
	priority int
}{{"BoundingBox:", 2}, {"DocumentMedia:", 1}, {"HiResBoundingBox:", 3}, {"PageBoundingBox:", 1}, {"PageMedia:", 1}}

// hasBox returns true if the program has a comment with a box.
func (c *comments) hasBox() bool { return c.box[0] != c.box[2] && c.box[1] != c.box[3] }

// readComments reads the comments of a program.
func readComments(program []byte) *comments {
	c := &comments{profiles: map[string][]byte{}}
	if start := bytes.Index(program, []byte("<?xpacket begin=")); start >= 0 {
		if end := bytes.Index(program[start:], []byte("<?xpacket end=")); end >= 0 {
			if last := bytes.IndexByte(program[start+end:], '>'); last >= 0 {
				c.profiles["xmp"] = program[start:][:end+last+1]
			}
		}
	}
	inside, priority, inks := false, 0, 0 // The first value tells that the comments are those of a different document in this one.
	version := false
	for rest := program; len(rest) > 0; {
		end := bytes.IndexAny(rest, "\r\n")
		if end < 0 {
			end = len(rest)
		}
		line := string(rest[:min(end, 4096)])
		rest = rest[min(end+1, len(rest)):]
		text, isComment := strings.CutPrefix(line, "%%")
		if strings.HasPrefix(line, "%!PS-") && !version {
			version = true
			c.properties.Set("ps:Level", line[2:])
			continue
		}
		if !isComment {
			if text, isComment = strings.CutPrefix(line, "%"); !isComment || !strings.HasPrefix(text, "Begin") {
				continue
			}
		}
		switch {
		case strings.HasPrefix(text, "BeginDocument:"):
			inside = true
		case strings.HasPrefix(text, "EndDocument:"), strings.HasPrefix(text, "EndDocument"):
			inside = false
		}
		if inside {
			continue
		}
		for _, name := range []string{"DocumentCustomColors:", "CMYKCustomColor:", "+ "} {
			if ink, found := strings.CutPrefix(text, name); found {
				if ink = strings.Trim(ink, " \t'\""); ink != "" {
					c.properties.Set("pdf:SpotColor-"+strconv.Itoa(inks), ink)
				}
				inks++
			}
		}
		if _, found := c.profiles["icc"]; !found && strings.HasPrefix(text, "BeginICCProfile:") {
			c.profiles["icc"] = hexadecimal(rest, -1)
		}
		if size, found := strings.CutPrefix(text, "BeginPhotoshop:"); found && c.profiles["8bim"] == nil {
			var n int
			if _, err := fmt.Sscan(size, &n); err == nil && n > 0 && n <= len(program) {
				c.profiles["8bim"] = hexadecimal(rest, n)
			}
		}
		for _, b := range boxes {
			values, found := strings.CutPrefix(text, b.name)
			box, ok := parseBox(values)
			if !found || !ok || b.priority < priority {
				continue
			}
			larger := abs(box[2]-box[0]) > abs(c.box[2]-c.box[0]) && abs(box[3]-box[1]) > abs(c.box[3]-c.box[1])
			if b.priority > priority || larger {
				c.box, priority = box, b.priority
			}
		}
	}
	return c
}

// abs returns the value without its sign.
func abs(v float64) float64 { return max(v, -v) }

// parseBox reads the four numbers of a box.
func parseBox(text string) (box [4]float64, ok bool) {
	fields := strings.Fields(text)
	if len(fields) < len(box) {
		return box, false
	}
	for i := range box {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || abs(v) > 1e6 {
			return box, false
		}
		box[i] = v
	}
	return box, box[0] < box[2] && box[1] < box[3]
}

// hexadecimal reads the bytes of a profile. They end at the next comment that starts with two percent signs.
//
// Parameters:
//   - text: the text after the start of the profile.
//   - size: the number of bytes, or -1.
func hexadecimal(text []byte, size int) []byte {
	if end := bytes.Index(text, []byte("%%")); end >= 0 {
		text = text[:end]
	}
	var out []byte
	digits := 0
	for _, c := range text {
		v := strings.IndexByte("0123456789abcdef", c|0x20)
		if v < 0 || c < '0' {
			continue
		}
		if digits&1 == 0 {
			if len(out) == size {
				break
			}
			out = append(out, byte(v<<4))
		} else {
			out[len(out)-1] |= byte(v)
		}
		digits++
	}
	return out
}

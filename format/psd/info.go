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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"encoding/binary"
	"iter"
	"slices"
	"strings"
)

// maxName is the highest number of characters in the name of a layer.
const maxName = 255

// copied has the keys of the information that the setting "psd:additional-info=selective" permits.
var copied = []string{
	"blnc", "blwh", "brit", "brst", "clbl", "clrL", "curv", "expA", "FMsk", "GdFl", "grdm", "hue ", "hue2", "infx", "knko", "lclr", "levl",
	"lnsr", "lfx2", "luni", "lrFX", "lspf", "lyid", "lyvr", "mixr", "nvrt", "phfl", "post", "PtFl", "selc", "shpa", "sn2P", "SoCo", "thrs",
	"tsly", "vibA",
}

// entries returns the parts of the additional information of a layer. Each part has the text "8BIM", a key, a size and the contents. The
// value of the sequence is the full part. It stops at the first part that is damaged.
//
// Parameters:
//   - info: the additional information.
func entries(info []byte) iter.Seq2[string, []byte] {
	return func(yield func(key string, part []byte) bool) {
		for len(info) >= 12 {
			size := 12 + int(binary.BigEndian.Uint32(info[8:]))
			if size > len(info) || !yield(string(info[4:8]), info[:size]) {
				return
			}
			info = info[size:]
		}
	}
}

// unicodeName returns the full name of a layer. The second result is false if there is no such name. As in ImageMagick, the name can have
// only characters of one byte, because all other names of a layer also have them.
//
// Parameters:
//   - info: the additional information.
func unicodeName(info []byte) (name string, found bool) {
	for key, part := range entries(info) {
		if !strings.EqualFold(key, "luni") {
			continue
		}
		part = part[12:]
		if len(part) < 4 {
			return "", false
		}
		count := int(binary.BigEndian.Uint32(part))
		if part = part[4:]; count > len(part)/2 || count > 256 {
			return "", false
		}
		text := make([]byte, 0, count)
		for ; len(text) < count; part = part[2:] {
			if part[0] != 0 {
				return "", false
			}
			text = append(text, part[1])
		}
		name, _, _ = strings.Cut(string(text), "\x00")
		return name, true
	}
	return "", false
}

// selectInfo returns the additional information that the writer keeps.
//
// Parameters:
//   - info: the information from the file.
//   - choice: "all", "selective" for the parts that do not depend on the samples, or a different text for nothing.
func selectInfo(info []byte, choice string) []byte {
	switch strings.ToLower(choice) {
	case "all":
		return info
	case "selective":
	default:
		return nil
	}
	var kept []byte
	for key, part := range entries(info) {
		if slices.Contains(copied, key) {
			kept = append(kept, part...)
		}
	}
	return kept
}

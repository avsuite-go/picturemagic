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

package command

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// FuzzRecords makes sure that a damaged IPTC profile does not stop the program.
func FuzzRecords(f *testing.F) {
	for _, data := range []string{"", "\x1c", "\x1c\x02\x05\x00\x02ab", "x\x1c\x02\x05\x80\x04\x00\x00\x00\x01a", "\x1c\x02\x05\xff\xffa\x01"} {
		f.Add([]byte(data))
	}
	f.Fuzz(func(_ *testing.T, data []byte) {
		for _, d := range dialects {
			for _, r := range d.records.read(data) {
				r.value()
			}
		}
	})
}

// TestDocumentFormats writes the formats without a session, as other programs do.
func TestDocumentFormats(t *testing.T) {
	m, err := raster.New(3, 2, raster.SRGB, raster.Alpha)
	if err != nil {
		t.Fatal(err)
	}
	for name := range dialects {
		var out bytes.Buffer
		if err := format.Encode(&out, []*raster.Image{m, m}, name, nil); err != nil {
			t.Error(name, err)
		}
		if !bytes.Contains(out.Bytes(), []byte("channelStatistics")) || name == "JSON" && !json.Valid(out.Bytes()) {
			t.Errorf("%s: the result is %.300q", name, &out)
		}
	}
}

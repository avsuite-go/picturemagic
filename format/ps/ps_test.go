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

package ps_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/pagetest"
	_ "github.com/avsuite-go/picturemagic/format/jp2"  // For the compression JPEG 2000.
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the compression JPEG.
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	_ "github.com/avsuite-go/picturemagic/format/ps"   // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/tiff" // For the fax methods, and for the previews.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() { os.Setenv("SOURCE_DATE_EPOCH", "1234567890") }

// names has a name for each writer.
var names = []string{"PS", "PS2", "PS3", "EPS", "EPS2", "EPS3", "EPSI"}

// TestKinds compares the bytes of files with the C program, for each kind of image and each compression.
func TestKinds(t *testing.T) {
	p := reftest.Find(t).WithFiles() // The name of the file is in the documents.
	for name, m := range pagetest.Kinds(t) {
		c := pagetest.Case{Images: []*raster.Image{m}}
		for _, to := range names {
			for _, c.Compression = range pagetest.Compressions {
				t.Run(name+"/"+c.Compression.String()+"/"+to, func(t *testing.T) { c.Compare(t, p, to) })
			}
		}
		t.Run(name+"/Zip/PS3", func(t *testing.T) { c.CompareZip(t, p, "PS3") })
	}
}

// TestPages compares the bytes of files with the C program, for the settings that change the page.
func TestPages(t *testing.T) {
	p := reftest.Find(t).WithFiles()
	cases := pagetest.Cases(t)
	for name, m := range map[string]*raster.Image{"stencil": pagetest.Bilevel(t, 30, 20), "gray stencil": reftest.Noise(t, 30, 20, raster.GRAY)} {
		cases[name] = pagetest.Case{Images: []*raster.Image{m}, Settings: []string{"ps3:imagemask", "true"}}
	}
	for name, c := range cases {
		for _, to := range names {
			if len(c.Images) == 1 || !format.Find(to).Single {
				t.Run(name+"/"+to, func(t *testing.T) { c.Compare(t, p, to) })
			}
		}
	}
}

// split returns the two parts of a file with a preview: the document, and the TIFF image.
func split(t *testing.T, file []byte) (document, picture []byte) {
	t.Helper()
	at := func(i int) int { return int(binary.LittleEndian.Uint32(file[i:])) }
	if len(file) < 30 || at(4) != 30 || at(20) != 30+at(8) || len(file) != at(20)+at(24) {
		t.Fatalf("the header is not correct: %x", file[:min(len(file), 30)])
	}
	return file[30:at(20)], file[at(20):]
}

// TestPreview compares the two parts of files with a preview with the C program.
func TestPreview(t *testing.T) {
	p := reftest.Find(t).WithFiles()
	images := pagetest.Kinds(t)
	images["few colors"] = reftest.Noise(t, 12, 13, raster.SRGB)
	images["large"] = reftest.Noise(t, 700, 300, raster.SRGB)
	images["large gray"] = reftest.Noise(t, 300, 600, raster.GRAY)
	for name, m := range images {
		for _, to := range []string{"EPT", "EPT2", "EPT3"} {
			t.Run(name+"/"+to, func(t *testing.T) {
				file := pagetest.File(t, m)
				list, err := format.Decode(file, "MIFF", nil)
				if err != nil {
					t.Fatal(err)
				}
				var b bytes.Buffer
				if err := format.Encode(&b, list, to, &format.EncodeOptions{Path: p.OutputName()}); err != nil {
					t.Fatal(err)
				}
				document, picture := split(t, b.Bytes())
				wantDocument, wantPicture := split(t, p.Run(t, file, "MIFF:-", to+":-"))
				if title := []byte("%%Title"); !bytes.Equal(after(document, title), after(wantDocument, title)) {
					t.Errorf("the document is different")
				}
				got, err := format.Decode(picture, "TIFF", nil)
				if err != nil {
					t.Fatal(err)
				}
				reftest.Same(t, got, p.Read(t, wantPicture, "TIFF"), 0)
			})
		}
	}
}

// after returns the lines after the line that starts with a text.
func after(document, start []byte) []byte {
	_, rest, _ := bytes.Cut(document, start)
	_, rest, _ = bytes.Cut(rest, []byte("\n"))
	return rest
}

// BenchmarkEncode measures the writer with each compression.
func BenchmarkEncode(b *testing.B) {
	images := []*raster.Image{reftest.Noise(b, 1024, 1024, raster.SRGB)}
	for _, c := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionLZW} {
		for _, to := range []string{"PS", "PS2"} {
			b.Run(to+"/"+c.String(), func(b *testing.B) {
				b.SetBytes(3 << 20)
				for b.Loop() {
					if err := format.Encode(&bytes.Buffer{}, images, to, &format.EncodeOptions{Compression: c}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

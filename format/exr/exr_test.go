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

package exr_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/imagelibs/openexr"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/exr"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// channels returns channels with the type Half. A name that ends with "32" or "u" gets the type Float or Uint, and a name that ends with
// "/2" has a quarter of the samples.
func channels(names string) []openexr.Channel {
	var list []openexr.Channel
	for name := range strings.FieldsSeq(names) {
		c := openexr.Channel{Type: openexr.HalfT, XSampling: 1, YSampling: 1}
		if text, found := strings.CutSuffix(name, "/2"); found {
			name, c.XSampling, c.YSampling = text, 2, 2
		}
		if text, found := strings.CutSuffix(name, "32"); found {
			name, c.Type = text, openexr.Float
		}
		if text, found := strings.CutSuffix(name, "u"); found {
			name, c.Type = text, openexr.Uint
		}
		c.Name = name
		list = append(list, c)
	}
	return list
}

// fill puts noise in a chunk. Some samples are negative or much more than 1. All are the same after the lossy methods for all processors.
func fill(c *openexr.Chunk) error {
	r := rand.New(rand.NewPCG(uint64(c.Y), 5))
	for channel := range c.Channels() {
		size := c.Channel(channel).Type.Size()
		for y := range c.Height {
			row := c.Row(channel, y)
			for x := 0; x < len(row); x += size {
				v := float32(math.Ldexp(r.Float64()-0.25, r.IntN(8)-3))
				if size == 2 {
					binary.LittleEndian.PutUint16(row[x:], uint16(openexr.HalfOf(v)))
				} else {
					binary.LittleEndian.PutUint32(row[x:], math.Float32bits(v))
				}
			}
		}
	}
	return nil
}

// lines returns a file with rows.
//
// Parameters:
//   - names: refer to [channels].
//   - window: the position of the pixels.
//   - c: the method.
func lines(names string, window openexr.Box, c openexr.Compression) formattest.File {
	h := openexr.NewHeader(1, 1, channels(names)...)
	h.DataWindow, h.Compression = window, c
	var b bytes.Buffer
	if err := openexr.Encode(&b, h, nil, fill); err != nil {
		panic(err) // This cannot occur, because the tests have correct headers.
	}
	return formattest.File{Name: names + " " + c.String(), Format: "EXR", Data: b.Bytes()}
}

// tiles returns a file with the channels G and Z and tiles of 5×4 pixels, without compression.
//
// Parameters:
//   - name: the name of the test.
//   - width, height: the size of the image.
//   - levels: the number for the smaller copies.
//   - flags: the numbers of the type of the file, such as 0x800 for deep data.
func tiles(name string, width, height int, levels byte, flags uint32) formattest.File {
	const tileWidth, tileHeight = 5, 4
	const sampleSizes = 2 + 4
	var b []byte
	number := func(values ...int) {
		for _, v := range values {
			b = binary.LittleEndian.AppendUint32(b, uint32(v))
		}
	}
	attribute := func(name, kind string, size int) {
		b = append(b, name+"\x00"+kind+"\x00"...)
		number(size)
	}
	number(20000630, int(2|flags))
	attribute("channels", "chlist", 2*18+1)
	for _, c := range []struct {
		name string
		kind int
	}{{"G", 1}, {"Z", 2}} {
		b = append(b, c.name+"\x00"...)
		number(c.kind, 0, 1, 1)
	}
	b = append(b, 0)
	attribute("compression", "compression", 1)
	b = append(b, 0)
	for _, window := range []string{"dataWindow", "displayWindow"} {
		attribute(window, "box2i", 16)
		number(0, 0, width-1, height-1)
	}
	attribute("lineOrder", "lineOrder", 1)
	b = append(b, 0)
	attribute("pixelAspectRatio", "float", 4)
	number(int(math.Float32bits(1)))
	attribute("screenWindowCenter", "v2f", 8)
	number(0, 0)
	attribute("screenWindowWidth", "float", 4)
	number(int(math.Float32bits(1)))
	attribute("tiles", "tiledesc", 9)
	number(tileWidth, tileHeight)
	b = append(b, levels)
	if flags&0x800 != 0 {
		for _, a := range [][2]string{{"name", "part"}, {"type", "deeptile"}} {
			attribute(a[0], "string", len(a[1]))
			b = append(b, a[1]...)
		}
		attribute("version", "int", 4)
		number(1)
		attribute("maxSamplesPerPixel", "int", 4)
		number(1)
		attribute("chunkCount", "int", 4)
		number(((width + tileWidth - 1) / tileWidth) * ((height + tileHeight - 1) / tileHeight))
	}
	b = append(b, 0)
	var chunks []byte
	columns, rows := (width+tileWidth-1)/tileWidth, (height+tileHeight-1)/tileHeight
	start := len(b) + 8*columns*rows
	for y := range rows {
		for x := range columns {
			size := sampleSizes * min(tileWidth, width-x*tileWidth) * min(tileHeight, height-y*tileHeight)
			b = binary.LittleEndian.AppendUint64(b, uint64(start+len(chunks)))
			for _, v := range []int{x, y, 0, 0, size} {
				chunks = binary.LittleEndian.AppendUint32(chunks, uint32(v))
			}
			samples := formattest.Random(size)
			for i := range samples {
				samples[i] &^= 0x40 // The numbers are finite.
			}
			chunks = append(chunks, samples...)
		}
	}
	return formattest.File{Name: name, Format: "EXR", Data: append(b, chunks...)}
}

// box returns a rectangle.
//
// Parameters:
//   - x, y: the first pixel.
//   - width, height: the size.
func box(x, y, width, height int) openexr.Box {
	return openexr.Box{MinX: x, MinY: y, MaxX: x + width - 1, MaxY: y + height - 1}
}

// change returns a file with a new name after a function changed its bytes.
func change(name string, f formattest.File, edit func(data []byte) []byte) formattest.File {
	return formattest.File{Name: name, Format: f.Format, Data: edit(bytes.Clone(f.Data))}
}

var (
	// many has 54 names.
	many = func() string {
		var b strings.Builder
		for i := range 54 {
			fmt.Fprintf(&b, "c%da ", i)
		}
		return b.String()
	}()

	simple = lines("B G R", box(0, 0, 7, 40), openexr.None)

	// suite has the files for the tests. ImageMagick reads these files with the library OpenEXR.
	suite = formattest.Suite{
		Files: []formattest.File{
			simple,
			lines("A B G R", box(-3, 5, 7, 40), openexr.RLE),
			lines("A32 B32 G32 R32", box(1, -7, 7, 40), openexr.ZIPS),
			lines("B G32 R", box(0, 0, 7, 40), openexr.ZIP),
			lines("B G R", box(0, 0, 9, 70), openexr.PIZ),
			lines("B32 G R", box(0, 0, 9, 40), openexr.PXR24),
			lines("A B G R", box(0, 0, 9, 40), openexr.B44),
			lines("Y", box(0, 0, 9, 40), openexr.B44A),
			lines("A B G R", box(0, 0, 9, 40), openexr.DWAA),
			lines("Y32", box(0, 0, 9, 300), openexr.DWAB),
			lines("Y", box(0, 0, 9, 3), openexr.None),
			lines("A Y", box(0, 0, 9, 3), openexr.None),
			lines("R", box(0, 0, 9, 3), openexr.None),
			lines("Z", box(0, 0, 9, 3), openexr.None),
			lines("green depth red rough", box(0, 0, 9, 3), openexr.None),
			lines("main.view.b main.view.g main.view.r main.view.z", box(0, 0, 9, 3), openexr.None),
			lines("main.b main.g other.r", box(0, 0, 9, 3), openexr.None),
			lines("main.b main.g r", box(0, 0, 9, 3), openexr.None),
			lines("BY/2 RY/2 Y", box(0, 0, 8, 40), openexr.None),
			lines("BY/2 RY/2 Y", box(2, 4, 8, 40), openexr.ZIP),
			lines("A BY/2 RY/2 Y", box(-2, -6, 8, 40), openexr.PIZ),
			lines("BY/2 RY/2 Y", box(0, 0, 8, 6), openexr.ZIPS),
			tiles("tiles", 13, 11, 0, 0x200),
			tiles("one tile", 5, 4, 0, 0x200),
			tiles("part of a tile", 3, 2, 0, 0x200),
		},
		Damaged: []formattest.File{
			{Name: "empty", Format: "EXR"},
			lines("Bu Gu Ru", box(0, 0, 9, 3), openexr.None),
			lines("B G R", box(0, 0, 1, 9), openexr.None),
			lines("B G R", box(0, 0, 9, 1), openexr.None),
			lines(many, box(0, 0, 9, 3), openexr.None),
			tiles("smaller copies", 13, 11, 1, 0x200),
			change("short", simple, func(data []byte) []byte { return data[:len(data)-9] }),
			change("only a header", simple, func(data []byte) []byte { return data[:300] }),
			change("wrong start", simple, func(data []byte) []byte { data[0] = 0; return data }),
		},
		Writers: []string{"EXR"},
		Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionRLE), formattest.Settings(raster.CompressionPiz),
			formattest.Settings(raster.CompressionB44), formattest.Settings(raster.CompressionB44A),
			formattest.Settings(raster.CompressionLZW), // A method that the format does not have.
			formattest.Settings(0, "exr:color-type", "rgb"), formattest.Settings(0, "exr:color-type", "RGBA"),
			formattest.Settings(0, "exr:color-type", "Y"), formattest.Settings(0, "exr:color-type", "YA"),
			formattest.Settings(0, "exr:color-type", "R"), formattest.Settings(0, "exr:color-type", "G"),
			formattest.Settings(0, "exr:color-type", "B"), formattest.Settings(0, "exr:color-type", "A"),
			formattest.Settings(0, "sampling-factor", "1x1"), formattest.Settings(0, "sampling-factor", "4:4:4"),
		},
		Records: "testdata/magick.zip",
		// The C program does not set the samples of channels that a file does not have. With these settings, new memory has zeros.
		Environment: []string{"MALLOC_PERTURB_=255", "GLIBC_TUNABLES=glibc.malloc.tcache_count=0"},
	}
)

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// results returns the samples of a file.
func results(t *testing.T, file []byte) []float32 {
	t.Helper()
	images, err := format.Find("EXR").Read(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	return images[0].Pix
}

// TestDeflate compares the samples in the files of the writer and of the C program. The bytes are different, because the Deflate
// function of Go is not that of the C library.
func TestDeflate(t *testing.T) {
	magick := reftest.Recorded(t, suite.Records).WithFiles()
	image := lines("A B G R", box(0, 0, 40, 70), openexr.None)
	for _, c := range []raster.Compression{raster.CompressionZipS, raster.CompressionZip, raster.CompressionPxr24, raster.CompressionDWAA, raster.CompressionDWAB} {
		images, err := format.Find("EXR").Read(image.Data, nil)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "EXR", &format.EncodeOptions{Compression: c}); err != nil {
			t.Fatal(err)
		}
		if want := magick.Run(t, image.Data, "EXR:-", "-compress", c.String(), "EXR:-"); !slices.Equal(results(t, b.Bytes()), results(t, want)) {
			t.Errorf("%v: the samples are different", c)
		}
	}
}

// TestColorDifferences compares the bytes for the color types that have fewer samples for the colors.
func TestColorDifferences(t *testing.T) {
	magick := reftest.Recorded(t, suite.Records).WithFiles()
	for _, file := range []formattest.File{lines("B G R", box(0, 0, 30, 28), openexr.None), lines("A B G R", box(0, 0, 8, 6), openexr.None)} {
		for _, pair := range []string{"exr:color-type YC", "exr:color-type yca", "sampling-factor 4:2:0", "sampling-factor 4:2:2",
			"sampling-factor 2x2", "sampling-factor 2x1", "sampling-factor 2:1:1", "sampling-factor 2", "sampling-factor 2:2:2"} {
			name, value, _ := strings.Cut(pair, " ")
			filetest.SameWriter(t, magick, file.Data, "EXR", "EXR", formattest.Settings(raster.CompressionNone, name, value))
		}
	}
}

// TestUnsupported makes sure that the port refuses contents that it does not have.
func TestUnsupported(t *testing.T) {
	version := bytes.Clone(simple.Data)
	version[4] = 3
	for name, data := range map[string][]byte{"version": version, "deep": tiles("", 13, 11, 0, 0x800).Data} {
		if _, err := format.Find("EXR").Read(data, nil); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	images, err := format.Find("EXR").Read(simple.Data, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := formattest.Settings(0, "exr:color-type", "YC")
	if err := format.Encode(&bytes.Buffer{}, images, "EXR", &o); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("size that is not even: the error is %v", err)
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }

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

package psd_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/psd"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// The compressions of a channel.
const (
	raw = iota
	rle
	zip
	zipDelta
)

// join returns the bytes of values with the high byte first. A value of the type int has 32 bits.
func join(values ...any) []byte {
	var b []byte
	for _, v := range values {
		switch v := v.(type) {
		case string:
			b = append(b, v...)
		case []byte:
			b = append(b, v...)
		case int:
			b = binary.BigEndian.AppendUint32(b, uint32(v))
		default:
			b, _ = binary.Append(b, binary.BigEndian, v)
		}
	}
	return b
}

// random returns bytes that look random but are always the same.
func random(n int) []byte {
	r := rand.New(rand.NewPCG(uint64(n), 7))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// deflate compresses the samples of a channel.
func deflate(data []byte) []byte {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write(data)
	z.Close()
	return b.Bytes()
}

// channel is one channel of a layer.
type channel struct {
	id     int16
	method uint16
	data   []byte
}

// planes returns the channels of a layer with random samples.
//
// Parameters:
//   - size: the number of bytes of a channel.
//   - method: the compression, but not RLE.
//   - ids: the numbers of the channels.
func planes(size int, method uint16, ids ...int16) []channel {
	var list []channel
	for i, id := range ids {
		data := random(size + i)[i:]
		if method >= zip {
			data = deflate(data)
		}
		list = append(list, channel{id, method, data})
	}
	return list
}

// layer describes a layer of a test file.
type layer struct {
	x, y, width, height int
	channels            []channel
	key                 string // The value "" selects "norm".
	opacity             uint8  // The value 0 selects 255.
	flags               uint8
	mask                []byte
	name                string
	info                []byte
}

// record returns the information of a layer.
//
// Parameters:
//   - large: the file is a PSB file.
func (l layer) record(large bool) []byte {
	b := join(l.y, l.x, l.y+l.height, l.x+l.width, uint16(len(l.channels)))
	for _, c := range l.channels {
		if b = join(b, c.id); large {
			b = join(b, 0)
		}
		b = join(b, 2+len(c.data))
	}
	if l.key == "" {
		l.key = "norm"
	}
	if l.opacity == 0 {
		l.opacity = 255
	}
	name := join(uint8(len(l.name)), l.name)
	name = append(name, make([]byte, -len(name)&3)...)
	details := join(len(l.mask), l.mask, 0, name, l.info)
	return join(b, "8BIM", l.key, l.opacity, uint8(0), l.flags, uint8(0), len(details), details)
}

// layerInfo returns the layers with their size.
//
// Parameters:
//   - large: the file is a PSB file.
//   - alpha: the full picture has an alpha channel.
//   - layers: the layers.
func layerInfo(large, alpha bool, layers ...layer) []byte {
	count := int16(len(layers))
	if alpha {
		count = -count
	}
	b := join(count)
	for _, l := range layers {
		b = append(b, l.record(large)...)
	}
	for _, l := range layers {
		for _, c := range l.channels {
			b = join(b, c.method, c.data)
		}
	}
	b = append(b, make([]byte, len(b)%2)...)
	if large {
		return join(0, len(b), b)
	}
	return join(len(b), b)
}

// parts describes a test file. Each image has 7×5 pixels.
type parts struct {
	large     bool
	channels  int
	depth     int
	mode      int
	palette   []byte
	resources []byte
	layers    []byte // The result of the function layerInfo and all bytes after it.
	method    uint16
	picture   []byte // The value nil selects random samples.
}

const width, height = 7, 5

// channelSize returns the number of bytes of a channel.
func channelSize(depth int) int { return (width*depth + 7) / 8 * height }

// bytes returns the file.
func (p parts) bytes() []byte {
	version := uint16(1)
	if p.large {
		version = 2
	}
	b := join("8BPS", version, "\x00\x00\x00\x00\x00\x00", uint16(p.channels), height, width, uint16(p.depth), uint16(p.mode))
	b = join(b, len(p.palette), p.palette, len(p.resources), p.resources)
	if p.large {
		b = join(b, 0)
	}
	picture := p.picture
	if picture == nil {
		picture = random(p.channels * channelSize(p.depth))
	}
	return join(b, len(p.layers), p.layers, p.method, picture)
}

// resource returns a resource without a name.
func resource(id uint16, data []byte) []byte {
	return join("8BIM", id, uint16(0), len(data), data, make([]byte, len(data)%2))
}

// block returns additional information with a key.
func block(key string, data []byte) []byte { return join("8BIM", key, len(data), data) }

// simple returns three layers for a file with red, green and blue.
//
// Parameters:
//   - depth: the number of bits of a sample.
//   - method: the compression of the samples.
func simple(depth int, method uint16) []layer {
	size := func(width, height int) int { return width * height * depth / 8 }
	name := join("8BIMluni", 12, 4, uint16('N'), uint16('a'), uint16('m'), uint16('e'))
	return []layer{
		{width: 7, height: 5, channels: planes(size(7, 5), method, 0, 1, 2), name: "Background"},
		{x: 2, y: -1, width: 4, height: 3, channels: planes(size(4, 3), method, -1, 0, 1, 2), key: "mul ", opacity: 77, name: "Short", info: name},
		{x: -3, y: 2, width: 6, height: 6, channels: planes(size(6, 6), method, 2, 1, 0, -1), key: "scrn", flags: 2},
		{x: 3, y: 3, name: "Group"},
	}
}

// files returns files that the reader accepts. The names tell what is special in a file.
func files() map[string][]byte {
	list := map[string][]byte{}
	for _, large := range []bool{false, true} {
		for _, depth := range []int{8, 16, 32} {
			name := fmt.Sprint(depth, " bits, large ", large, ", ")
			for mode, channels := range map[int][]int{1: {1, 2, 3}, 3: {3, 4, 5}, 4: {4, 5}, 7: {1, 3, 4}, 8: {1}, 9: {3, 4}} {
				for _, count := range channels {
					p := parts{large: large, channels: count, depth: depth, mode: mode}
					if depth == 32 { // Random bytes can be numbers that are not usual.
						p.picture = bytes.Repeat(join(float32(0.25), float32(1), float32(0), float32(0.7), float32(0.1)), 7*count)
					}
					list[fmt.Sprint(name, "mode ", mode, ", channels ", count)] = p.bytes()
				}
			}
			if depth == 32 {
				continue
			}
			for method := range uint16(4) {
				if method == rle {
					continue
				}
				layers := simple(depth, method)
				p := parts{large: large, channels: 3, depth: depth, mode: 3, layers: layerInfo(large, false, layers...)}
				list[fmt.Sprint(name, "layers ", method)] = p.bytes()
				p.layers = layerInfo(large, true, layers...)
				p.channels = 4
				list[fmt.Sprint(name, "layers and alpha ", method)] = p.bytes()
			}
		}
	}
	list["bitmap"] = parts{channels: 1, depth: 1}.bytes()
	list["palette"] = parts{channels: 1, depth: 8, mode: 2, palette: random(768)}.bytes()
	list["palette, alpha"] = parts{channels: 2, depth: 8, mode: 2, palette: random(768)}.bytes()
	list["gray, layers"] = parts{channels: 1, depth: 8, mode: 1, layers: layerInfo(false, false,
		layer{width: 7, height: 5, channels: planes(35, raw, 0)}, layer{x: 1, width: 3, height: 3, channels: planes(9, zip, 0, -1)})}.bytes()
	list["inks, layers"] = parts{channels: 5, depth: 8, mode: 4, layers: layerInfo(false, true,
		layer{width: 7, height: 5, channels: planes(35, raw, 0, 1, 2, 3)}, layer{x: 1, width: 3, height: 3, opacity: 99, channels: planes(9, zip, 0, 1, 2, 3, -1)})}.bytes()

	three := func(more ...layer) parts {
		return parts{channels: 3, depth: 8, mode: 3, layers: layerInfo(false, false, append(simple(8, raw), more...)...)}
	}
	list["more channels"] = three(layer{width: 4, height: 4, channels: planes(16, raw, 0, 1, 2, 3, 4, -1)}).bytes()
	runs := bytes.Repeat([]byte{2, 1, 2, 3, 0xfe, 9, 0x80}, 15)
	packed := three()
	packed.method, packed.picture = rle, join(bytes.Repeat([]byte{0, 7}, 15), bytes.Repeat([]byte{3, 1, 2, 3, 4, 0xfe, 9}, 15))
	list["packed picture"] = packed.bytes()
	list["packed layer"] = three(layer{width: 6, height: 5, channels: []channel{{0, rle, join(bytes.Repeat([]byte{0, 7}, 5), runs[:35])},
		{1, rle, join(bytes.Repeat([]byte{0, 7}, 5), runs[:35])}, {2, rle, join(bytes.Repeat([]byte{0, 7}, 5), runs[:35])}}}).bytes()

	// The position of a mask is that of the layer, or relative to it. A mask can also be not in use.
	for i, flags := range []uint8{0, 1, 2, 3} {
		masked := append(planes(12, raw, 0, 1, 2, -1), channel{-2, raw, random(6)})
		list[fmt.Sprint("mask ", i)] = three(layer{x: 1, y: 1, width: 4, height: 3, channels: masked,
			mask: join(2, 1, 4, 4, uint8(0), flags, uint16(0))}).bytes()
	}

	// Files with 16 and 32 bits have the layers in a block after an empty size.
	deep := parts{channels: 3, depth: 16, mode: 3}
	info := layerInfo(false, false, simple(16, zipDelta)...)
	deep.layers = join(0, 0, "8BIMLr16", info)
	list["block Lr16"] = deep.bytes()
	deep.layers = join(0, 0, "8BIMMt16", 0, "8BIMLr16", info)
	deep.channels = 4
	list["block Mt16"] = deep.bytes()
	float := parts{channels: 3, depth: 32, mode: 3, picture: make([]byte, 3*channelSize(32))}
	float.layers = join(0, 0, "8BIMLr32", layerInfo(false, false,
		layer{width: 2, height: 1, channels: []channel{{0, zipDelta, deflate([]byte{0x3f, 0, 0xc1, 0x80, 0x80, 0, 0, 0})},
			{1, raw, join(float32(0.5), float32(1))}, {2, zip, deflate(join(float32(0), float32(0.1)))}}}))
	list["block Lr32"] = float.bytes()

	resources := join(resource(0x03ed, join(150<<16, uint16(1), uint16(1), 75<<16, uint16(1), uint16(1))), resource(0x0404, []byte("\x1c\x02\x05\x00\x01a")))
	described := three()
	described.resources = resources
	list["resources"] = described.bytes()
	described.resources = join(resources, resource(0x0421, []byte{0, 0, 0, 1, 0, 0}))
	list["no picture"] = described.bytes()
	return list
}

// damaged returns files that the reader refuses.
func damaged() map[string][]byte {
	good := parts{channels: 3, depth: 8, mode: 3, layers: layerInfo(false, false, simple(8, raw)...)}
	change := func(position int, value ...byte) []byte {
		b := good.bytes()
		copy(b[position:], value)
		return b
	}
	with := func(l layer) []byte {
		p := good
		p.layers = layerInfo(false, false, l)
		return p.bytes()
	}
	whole := good.bytes()
	return map[string][]byte{
		"empty": {}, "header": whole[:20], "layers": whole[:200], "picture": parts{channels: 3, depth: 8, mode: 3, picture: random(104)}.bytes(),
		"version": change(5, 3), "no channels": change(12, 0, 0), "57 channels": change(12, 0, 57), "2 channels": change(12, 0, 2),
		"no rows": change(14, 0, 0, 0, 0), "7 bits": change(23, 7), "1 bit": change(23, 1), "mode": change(25, 5),
		"no layers": change(42, 0, 0), "no palette": change(25, 2),
		"palette numbers":  parts{channels: 1, depth: 8, mode: 2, palette: random(6)}.bytes(),
		"palette channels": parts{channels: 4, depth: 8, mode: 2, palette: random(768)}.bytes(),
		"resources":        parts{channels: 3, depth: 8, mode: 3, resources: []byte("8BPS1234")}.bytes(),
		"picture method":   parts{channels: 3, depth: 8, mode: 3, method: zip}.bytes(),
		"negative size":    with(layer{width: -1, height: 5, channels: planes(35, raw, 0, 1, 2)}),
		"no blue":          with(layer{width: 7, height: 5, channels: planes(35, raw, 0, 1)}),
		"channel method":   with(layer{width: 7, height: 5, channels: planes(35, 4, 0, 1, 2)}),
		"mask size":        with(layer{width: 7, height: 5, channels: planes(35, raw, 0, 1, 2), mask: []byte{1}}),
		"not zip":          with(layer{width: 7, height: 5, channels: append(planes(35, raw, 0, 1), channel{2, zip, random(35)})}),
	}
}

// TestDecodeReference compares the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for name, data := range files() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			images, err := format.Decode(data, "PSD", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, images, magick.Read(t, data, "PSD"), 0)
			for _, name := range []string{"tiff:XResolution", "tiff:YResolution"} { // The C program removes them after the reader.
				images[0].Properties.Delete(name)
			}
			magick.SameMetadata(t, images[0], data, "PSD")
		})
	}
}

// TestDecodeDamaged tests that the reader and the C program refuse the same files.
func TestDecodeDamaged(t *testing.T) {
	for name, data := range damaged() {
		if _, err := format.Find("PSD").Read(data, nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	magick := reftest.Find(t)
	for name, data := range damaged() {
		if output, err := magick.Try(data, "PSD:-", "INFO:-"); err == nil {
			t.Errorf("%s: the C program reads it: %s", name, output)
		}
	}
}

// TestLimits tests that the limits prevent large images.
func TestLimits(t *testing.T) {
	for _, data := range [][]byte{
		parts{channels: 3, depth: 8, mode: 3}.bytes(),
		parts{channels: 3, depth: 8, mode: 3, layers: layerInfo(false, false, simple(8, raw)...)}.bytes(),
	} {
		_, err := format.Decode(data, "PSD", &format.DecodeOptions{Limits: &format.Limits{Memory: 100}})
		if !errors.Is(err, format.ErrLimit) {
			t.Errorf("the error is %v", err)
		}
	}
	wide := parts{channels: 3, depth: 8, mode: 3}.bytes()
	binary.BigEndian.PutUint32(wide[18:], 30001)
	if _, err := format.Decode(wide, "PSD", nil); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error for a PSD file with 30001 columns is %v", err)
	}
}

// decode reads a file. The test stops if there is an error.
//
// Parameters:
//   - data: the file.
//   - defines: the names and the values of the settings.
func decode(t testing.TB, data []byte, defines ...string) []*raster.Image {
	t.Helper()
	o := &format.DecodeOptions{}
	for i := 0; i+1 < len(defines); i += 2 {
		o.Defines.Set(defines[i], defines[i+1])
	}
	images, err := format.Decode(data, "PSD", o)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// settings returns the settings for a writer.
//
// Parameters:
//   - compression: the compression.
//   - defines: the names and the values of the special settings.
func settings(compression raster.Compression, defines ...string) *format.EncodeOptions {
	o := &format.EncodeOptions{Compression: compression}
	for i := 0; i+1 < len(defines); i += 2 {
		o.Defines.Set(defines[i], defines[i+1])
	}
	return o
}

// encode writes images. The test stops if there is an error.
//
// Parameters:
//   - images: the images.
//   - name: the format.
//   - o: the settings.
func encode(t testing.TB, images []*raster.Image, name string, o *format.EncodeOptions) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, images, name, o); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestEncodeReference compares the bytes of the writer with those of the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	sources := files()
	names := []string{
		"8 bits, large false, layers 0", "16 bits, large false, layers 0", "8 bits, large false, layers and alpha 2", "inks, layers",
		"palette", "resources", "block Lr16", "16 bits, large true, mode 4, channels 5", "8 bits, large false, mode 1, channels 1",
	}
	for _, name := range names {
		for _, to := range []string{"PSD", "PSB"} {
			for _, o := range []*format.EncodeOptions{
				settings(raster.CompressionNone), settings(raster.CompressionRLE), settings(raster.CompressionLZW),
				settings(raster.CompressionRLE, "psd:write-layers", "false"), settings(raster.CompressionRLE, "psd:additional-info", "all"),
				settings(raster.CompressionRLE, "psd:additional-info", "selective"),
			} {
				filetest.SameWriter(t, magick, sources[name], "PSD", to, *o)
			}
		}
	}
	filetest.SameWriter(t, magick, sources["palette"], "PSD", "PSD", *settings(raster.CompressionRLE, "type", "TrueColor"))
	filetest.SameWriter(t, magick, sources["8 bits, large false, mode 3, channels 3"], "PSD", "PSD", *settings(raster.CompressionNone, "colorspace", "CMYK"))
}

// TestRunsReference compares the compression RLE with the C program for rows with many runs.
func TestRunsReference(t *testing.T) {
	magick := reftest.Find(t)
	r := rand.New(rand.NewPCG(3, 4))
	for width := 1; width < 700; width += 1 + width/3 {
		m, err := raster.New(width, 40, raster.GRAY)
		if err != nil {
			t.Fatal(err)
		}
		value := float32(0)
		for i := range m.Pix {
			if r.IntN(1+i/m.Width()*4) == 0 {
				value = raster.From8(uint8(r.IntN(4)))
			}
			m.Pix[i] = value
		}
		file := encode(t, []*raster.Image{m}, "PSD", settings(raster.CompressionNone, "psd:write-layers", "false"))
		filetest.SameWriter(t, magick, file, "PSD", "PSD", *settings(raster.CompressionRLE))
	}
}

// TestZip tests the compression ZIP and the other variants that the C program cannot write correctly: the C program must read the file,
// and the samples must not change.
func TestZip(t *testing.T) {
	magick := reftest.Find(t)
	bilevel := reftest.Noise(t, 13, 9, raster.GRAY)
	for i, v := range bilevel.Pix {
		bilevel.Pix[i] = raster.Max
		if v < raster.Max/2 {
			bilevel.Pix[i] = 0
		}
	}
	bilevel.Depth = 1
	gray, color := reftest.Noise(t, 9, 6, raster.GRAY), reftest.Noise(t, 13, 9, raster.SRGB)
	for name, images := range map[string][]*raster.Image{
		"zip": decode(t, files()["16 bits, large false, layers 0"]), "inks": decode(t, files()["inks, layers"]),
		"bitmap": {bilevel}, "gray layers": {gray, gray, gray}, "gray and color": {color, gray, color},
	} {
		for _, to := range []string{"PSD", "PSB"} {
			t.Run(name+" "+to, func(t *testing.T) {
				o := settings(raster.CompressionZip)
				file := encode(t, images, to, o)
				got := decode(t, file)
				if images[0].Depth > 1 { // The C program does not read its own files with the compression ZIP and one bit.
					reftest.Same(t, got, magick.Read(t, file, to), 0)
				} else if !slices.Equal(got[1].Pix, images[0].Pix) {
					t.Error("the samples are different")
				}
				if again := encode(t, got, to, o); !bytes.Equal(again, file) {
					t.Error("the second file is different")
				}
				if len(images) > 1 && len(got) != len(images) {
					t.Errorf("the file has %d images, not %d", len(got), len(images))
				}
			})
		}
	}
}

// TestUnify tests which images can stay gray or keep their palette.
func TestUnify(t *testing.T) {
	gray, color, inks := reftest.Noise(t, 3, 2, raster.GRAY), reftest.Noise(t, 3, 2, raster.SRGB), reftest.Noise(t, 3, 2, raster.CMYK)
	gray.Depth, color.Depth, inks.Depth = 8, 8, 8
	deep := gray.Clone()
	deep.Depth = 12
	profiled := color.Clone()
	profiled.Profiles.Set("icc", []byte("x"))
	for i := range profiled.Pix {
		profiled.Pix[i] = 0
	}
	palette := decode(t, files()["palette"])[0]
	other := palette.Clone()
	other.Palette[0].Red++
	list := func(images ...*raster.Image) []*raster.Image { return images }
	for name, test := range map[string]struct {
		images  []*raster.Image
		options *format.EncodeOptions
		want    string
	}{
		"gray":           {list(gray, gray), nil, "Gray 8 false"},
		"depth":          {list(gray, deep), nil, "Gray 16 false"},
		"gray and color": {list(gray, color), nil, "sRGB 8 false"},
		"profile":        {list(profiled), nil, "sRGB 8 false"},
		"inks":           {list(inks, color, gray), nil, "CMYK 8 false"},
		"inks later":     {list(color, inks), nil, "sRGB 8 false"},
		"setting":        {list(color, palette), settings(0, "colorspace", "CMYK"), "CMYK 8 false"},
		"palette":        {list(palette, palette), nil, "sRGB 8 true"},
		"palettes":       {list(palette, other), nil, "sRGB 8 false"},
		"direct":         {list(palette), settings(0, "type", "TrueColor"), "sRGB 8 false"},
	} {
		o := test.options
		if o == nil {
			o = &format.EncodeOptions{}
		}
		images, err := psd.Unify(test.images, o)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, m := range images {
			if got := fmt.Sprint(m.Space, " ", m.Depth, " ", m.Has(raster.Index)); got != test.want {
				t.Errorf("%s: the result is %s, not %s", name, got, test.want)
			}
		}
	}
}

// TestMask tests that the writer restores the samples and the masks that the reader multiplies.
func TestMask(t *testing.T) {
	for _, flags := range []uint8{0, 2} {
		for _, outside := range []uint8{0, 255} {
			channels := []channel{{0, raw, random(12)}, {1, raw, random(12)}, {2, raw, random(12)}, {-1, raw, bytes.Repeat([]byte{200}, 12)}, {-2, raw, []byte{51, 102, 153, 204}}}
			data := parts{channels: 3, depth: 8, mode: 3, layers: layerInfo(false, false,
				layer{x: 1, y: 1, width: 4, height: 3, channels: channels, mask: join(2, 2, 4, 4, outside, flags, uint16(0))})}.bytes()
			images := decode(t, data, "psd:preserve-opacity-mask", "true")
			m, mask := images[1], images[1].Layer.Mask
			if mask == nil || mask.Page != (raster.Page{X: 2, Y: 2, Width: 2, Height: 2}) || mask.Layer.Hidden() != (flags == 2) {
				t.Fatalf("the mask is %+v", mask)
			}
			alpha := func(x, y int) uint8 { return raster.To8(m.Row(y)[4*x+3]) }
			want := [2]uint8{200, 40} // The pixel (0,0) is outside of the mask, and the pixel (1,1) has the mask value 51.
			if flags == 2 {
				want[1] = 200
			} else if outside == 0 {
				want[0] = 0
			}
			if got := [2]uint8{alpha(0, 0), alpha(1, 1)}; got != want {
				t.Errorf("flags %d, outside %d: alpha is %d, not %d", flags, outside, got, want)
			}
			again := decode(t, encode(t, images, "PSD", nil), "psd:preserve-opacity-mask", "true")
			if !slices.Equal(again[1].Pix, m.Pix) || !slices.Equal(again[1].Layer.Mask.Pix, mask.Pix) || again[1].Layer.Mask.Page != mask.Page ||
				again[1].Layer.Mask.Background != mask.Background || again[1].Layer.Mask.Layer.Hidden() != mask.Layer.Hidden() {
				t.Errorf("flags %d, outside %d: the second image is different", flags, outside)
			}
		}
	}
}

// TestLayers tests the functions for the tag of a TIFF file with the two orders of the bytes.
func TestLayers(t *testing.T) {
	for _, name := range []string{"8 bits, large false, layers and alpha 0", "16 bits, large false, layers 2", "gray, layers", "inks, layers"} {
		for _, compression := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionZip} {
			for _, littleEndian := range []bool{false, true} {
				images := decode(t, files()[name])
				o := settings(compression)
				unified, err := psd.Unify(images, o)
				if err != nil {
					t.Fatal(err)
				}
				data, err := psd.WriteLayers(unified[0], unified[1:], littleEndian, o)
				if err != nil {
					t.Fatal(err)
				}
				again, err := psd.ReadLayers(data, unified[0], littleEndian, &format.DecodeOptions{Limits: &format.Limits{}})
				if err != nil {
					t.Fatalf("%s, %v, %v: %v", name, compression, littleEndian, err)
				}
				if len(again) != len(images)-1 {
					t.Fatalf("%s: %d layers, not %d", name, len(again), len(images)-1)
				}
				for i, m := range again {
					want := images[i+1]
					label, _ := m.Properties.Get("label")
					wanted, _ := want.Properties.Get("label")
					if label != wanted || m.Page != want.Page || m.Layer.Compose != want.Layer.Compose || !slices.Equal(m.Pix, want.Pix) {
						t.Errorf("%s, %v, %v: layer %d is different", name, compression, littleEndian, i)
					}
				}
			}
		}
	}
	m := reftest.Noise(t, 3, 2, raster.SRGB)
	m.Depth = 12
	if _, err := psd.ReadLayers(join(4, uint16(1), uint16(0)), m, false, &format.DecodeOptions{Limits: &format.Limits{}}); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error for 12 bits is %v", err)
	}
}

// FuzzDecode tests that the reader does not stop the program, and that the writer accepts each image of the reader.
func FuzzDecode(f *testing.F) {
	for _, list := range []map[string][]byte{files(), damaged()} {
		for _, data := range list {
			f.Add(data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}}
		o.Defines.Set("psd:preserve-opacity-mask", "true")
		images, err := format.Find("PSD").Read(data, o)
		if err != nil {
			return
		}
		for _, compression := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionZip} {
			if again := decode(t, encode(t, images, "PSB", settings(compression))); len(images) > 1 && len(again) != len(images) {
				t.Fatalf("%d images, not %d", len(again), len(images))
			}
		}
	})
}

// photograph returns two layers with smooth colors and a small quantity of noise, and a third layer with large equal areas. Each
// has two million pixels.
func photograph(b *testing.B, depth int) []*raster.Image {
	b.Helper()
	const width, height = 1920, 1080
	var images []*raster.Image
	r := rand.New(rand.NewPCG(5, 6))
	for i := range 3 {
		m, err := raster.New(width, height, raster.SRGB, raster.Alpha)
		if err != nil {
			b.Fatal(err)
		}
		m.Depth = depth
		for p := range width * height {
			x, y := p%width, p/width
			color := [4]int{x * 255 / width, y * 255 / height, (x + y) * 255 / (width + height), 255}
			if i == 2 {
				color = [4]int{x / 200 * 20, y / 100 * 20, 0, x / 960 * 255}
			}
			for c, v := range color {
				if i < 2 && c < 3 {
					v = max(v-r.IntN(3), 0)
				}
				m.Pix[4*p+c] = raster.From8(uint8(v))
			}
		}
		images = append(images, m)
	}
	return images
}

// benchmark measures a function for each depth and for each compression.
func benchmark(b *testing.B, run func(b *testing.B, images []*raster.Image, o *format.EncodeOptions)) {
	for _, depth := range []int{8, 16} {
		images := photograph(b, depth)
		for _, compression := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionZip} {
			b.Run(fmt.Sprintf("%d/%v", depth, compression), func(b *testing.B) { run(b, images, settings(compression)) })
		}
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	benchmark(b, func(b *testing.B, images []*raster.Image, o *format.EncodeOptions) {
		data := encode(b, images, "PSD", o)
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			decode(b, data)
		}
	})
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	benchmark(b, func(b *testing.B, images []*raster.Image, o *format.EncodeOptions) {
		for b.Loop() {
			if err := format.Encode(io.Discard, images, "PSD", o); err != nil {
				b.Fatal(err)
			}
		}
	})
}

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

package tiff_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
)

// file is a test file.
type file struct {
	name string
	data []byte
}

// source describes a test file with random samples.
type source struct {
	width, height int
	samples, bits int
	photometric   int
	method        codec.Method
	predictor     int
	float         bool
	subX, subY    int
	tileWidth     int  // The width and the height of a tile, or 0 for strips.
	rows          int  // The number of rows in a strip.
	noRows        bool // Leaves out the tag RowsPerStrip.
	separate      bool
	big           bool // Writes a BigTIFF file.
	bigEndian     bool
	reversed      bool
	level         int // The quality for WebP.
	extras        []uint64
	more          func(w *ifd.Writer, d *ifd.Directory) // Adds or replaces tags.
	jpeg          codec.JPEGOptions
	lerc          codec.LERCOptions
	pixels        []byte // The contents of each strip, or nil for random samples.
}

// tile returns the size of a strip or a tile.
func (s *source) tile() (width, height int) {
	if s.tileWidth > 0 {
		return s.tileWidth, s.tileWidth
	}
	return s.width, s.rows
}

// add writes the image to a file.
//
// Parameters:
//   - w: the file.
//   - random: the source of the samples.
func (s source) add(w *ifd.Writer, random *rand.Rand) {
	if s.width == 0 {
		s.width, s.height = 37, 23
	}
	if s.rows == 0 {
		s.rows = s.height
	}
	if s.subX == 0 {
		s.subX, s.subY = 1, 1
	}
	if s.method == 0 {
		s.method = codec.None
	}
	width, height := s.tile()
	samples, planes := s.samples, 1
	if s.separate {
		samples, planes = 1, s.samples
	}
	rowBytes := (width*samples*s.bits + 7) / 8
	if s.subX*s.subY > 1 {
		rowBytes = (width + s.subX - 1) / s.subX * (s.subX*s.subY + 2) // The bytes of subY rows.
	}
	block := codec.Block{
		Method: s.method, Predictor: s.predictor, Level: 5 + s.level, JPEG: s.jpeg, LERC: s.lerc, Width: width, Samples: samples, Bits: s.bits, Float: s.float,
		RowBytes: rowBytes / s.subY, BigEndian: s.bigEndian, Reversed: s.reversed,
	}
	var offsets, counts []uint64
	across, down := (s.width+width-1)/width, (s.height+height-1)/height
	for i := range across * down * planes {
		rows := height
		if s.tileWidth == 0 { // The last strip has only the rows of the image.
			rows = min(height, s.height-i%down*height)
		}
		size := rowBytes * ((rows + s.subY - 1) / s.subY)
		data := slices.Clone(s.pixels)
		if data == nil {
			var err error
			if data, err = block.Encode(s.random(size, random)); err != nil {
				panic(err)
			}
		}
		offsets, counts = append(offsets, w.Append(data)), append(counts, uint64(len(data)))
	}
	d := &ifd.Directory{}
	short := func(id uint16, values ...uint64) { w.SetIntegers(d, id, ifd.Short, values...) }
	w.SetSize(d, 256, s.width)
	w.SetSize(d, 257, s.height)
	short(258, slices.Repeat([]uint64{uint64(s.bits)}, s.samples)...)
	short(259, uint64(s.method))
	if tables, err := block.JPEGTables(); err == nil && tables != nil {
		d.Set(347, ifd.Undefined, len(tables), tables)
	}
	short(262, uint64(s.photometric))
	short(277, uint64(s.samples))
	if s.tileWidth > 0 {
		w.SetSize(d, 322, width)
		w.SetSize(d, 323, height)
		w.SetOffsets(d, 324, offsets)
		w.SetOffsets(d, 325, counts)
	} else {
		w.SetOffsets(d, 273, offsets)
		w.SetOffsets(d, 279, counts)
		if !s.noRows {
			w.SetSize(d, 278, s.rows)
		}
	}
	if s.reversed {
		short(266, 2)
	}
	if s.separate {
		short(284, 2)
	}
	if s.predictor != 0 {
		short(317, uint64(s.predictor))
	}
	if s.extras != nil {
		short(338, s.extras...)
	}
	if s.float {
		short(339, slices.Repeat([]uint64{3}, s.samples)...)
	}
	if s.photometric == 3 {
		colors := make([]uint64, 3<<s.bits)
		for i := range colors {
			colors[i] = random.Uint64N(65536)
		}
		short(320, colors...)
	}
	if s.photometric == 6 {
		short(530, uint64(s.subX), uint64(s.subY))
	}
	if s.more != nil {
		s.more(w, d)
	}
	if err := w.Finish(d); err != nil {
		panic(err)
	}
}

// random returns the samples of a strip. Equal bytes are frequent, because the compressions use them.
//
// Parameters:
//   - size: the number of bytes.
//   - random: the source of the samples.
func (s *source) random(size int, random *rand.Rand) []byte {
	data := make([]byte, 0, size+8)
	for len(data) < size {
		switch v := 1.3*random.Float64() - 0.1; {
		case !s.float:
			data = append(data, bytes.Repeat([]byte{byte(random.Uint32())}, 1+random.IntN(5)*random.IntN(2))...)
		case s.bits == 16:
			data = binary.LittleEndian.AppendUint16(data, uint16(random.UintN(0x7c00)))
		case s.bits == 24:
			data = append(data, byte(random.Uint32()), byte(random.Uint32()), byte(random.UintN(0x7f)))
		case s.bits == 32:
			data = binary.LittleEndian.AppendUint32(data, math.Float32bits(float32(v)))
		default:
			data = binary.LittleEndian.AppendUint64(data, math.Float64bits(v))
		}
	}
	return data[:size]
}

// file returns the file that a list of descriptions gives.
//
// Parameters:
//   - name: the name of the test.
//   - images: the images. The first one selects the order of the bytes and the variant.
func newFile(name string, images ...source) file {
	w := ifd.NewWriter(images[0].bigEndian, images[0].big)
	random := rand.New(rand.NewPCG(uint64(len(name)), 7))
	for _, s := range images {
		s.bigEndian = images[0].bigEndian
		s.add(w, random)
	}
	return file{name, w.Data}
}

// colorKinds has the usual combinations of samples.
var colorKinds = []struct {
	name        string
	photometric int
	samples     int
	extras      []uint64
}{
	{"white is zero", 0, 1, nil},
	{"gray", 1, 1, nil},
	{"gray alpha", 1, 2, []uint64{2}},
	{"RGB", 2, 3, nil},
	{"RGB alpha", 2, 4, []uint64{2}},
	{"RGB associated alpha", 2, 4, []uint64{1}},
	{"RGB unknown", 2, 4, nil},
	{"RGB alpha unknown", 2, 6, []uint64{2, 0, 0}},
	{"CMYK", 5, 4, nil},
	{"CMYK alpha", 5, 5, []uint64{2}},
}

// files returns the files for the comparison with the C program.
func files(t testing.TB) []file {
	var list []file
	add := func(name string, images ...source) { list = append(list, newFile(name, images...)) }
	for _, k := range colorKinds {
		s := source{photometric: k.photometric, samples: k.samples, extras: k.extras}
		for _, bits := range []int{1, 2, 4, 5, 8, 10, 12, 16, 17, 24, 32} {
			s.bits, s.bigEndian = bits, bits%3 == 0
			add(fmt.Sprintf("%s %d", k.name, bits), s)
		}
		s.float = true
		for _, bits := range []int{16, 24, 32, 64} {
			s.bits, s.bigEndian = bits, bits%3 == 0
			add(fmt.Sprintf("%s float %d", k.name, bits), s)
		}
	}
	for _, bits := range []int{1, 2, 3, 4, 8, 16} {
		add(fmt.Sprintf("palette %d", bits), source{photometric: 3, samples: 1, bits: bits, rows: 5})
		add(fmt.Sprintf("palette alpha %d", bits), source{photometric: 3, samples: 2, bits: bits, extras: []uint64{2}})
	}
	rgb := source{photometric: 2, samples: 3, bits: 8, rows: 6}
	for _, method := range []codec.Method{codec.None, codec.PackBits, codec.LZW, codec.Deflate, codec.OldDeflate, codec.LZMA, codec.Zstd} {
		s := rgb
		s.method = method
		add(fmt.Sprintf("method %d", method), s)
		s.separate = true
		add(fmt.Sprintf("method %d separate", method), s)
		s.tileWidth = 16
		add(fmt.Sprintf("method %d separate tiles", method), s)
		s.separate, s.bigEndian, s.reversed = false, true, true
		add(fmt.Sprintf("method %d tiles reversed", method), s)
		if codec.CanPredict(method) {
			for _, bits := range []int{8, 16, 32, 64} {
				s := source{photometric: 2, samples: 3, bits: bits, rows: 6, method: method, bigEndian: bits != 8}
				if bits < 64 {
					s.predictor = 2
					add(fmt.Sprintf("method %d predictor 2 %d", method, bits), s)
				}
				if bits > 8 {
					s.predictor, s.float = 3, true
					add(fmt.Sprintf("method %d predictor 3 %d", method, bits), s)
				}
			}
		}
	}
	for _, method := range []codec.Method{codec.Fax3, codec.Fax4} {
		s := source{photometric: 0, samples: 1, bits: 1, rows: 6, method: method}
		add(fmt.Sprintf("method %d", method), s)
		s.photometric, s.reversed = 1, true
		add(fmt.Sprintf("method %d reversed", method), s)
	}
	for _, x := range []int{1, 2, 4} {
		for _, y := range []int{1, 2, 4} {
			s := source{photometric: 6, samples: 3, bits: 8, rows: 8, subX: x, subY: y, method: codec.LZW}
			add(fmt.Sprintf("YCbCr %d %d", x, y), s)
			s.tileWidth = 16
			add(fmt.Sprintf("YCbCr %d %d tiles", x, y), s)
		}
	}
	for _, k := range colorKinds {
		s := source{photometric: k.photometric, samples: k.samples, extras: k.extras, bits: 8, rows: 16, method: codec.JPEG}
		s.jpeg.Quality = 90
		if k.samples <= 4 { // A scan of JPEG has a maximum of four components.
			add("JPEG "+k.name, s)
		}
		s.separate = true
		add("JPEG separate "+k.name, s)
		if s.separate = false; k.samples == 3 || k.samples == 4 && k.photometric == 2 {
			s.method = codec.WebP
			add("WebP "+k.name, s)
			s.level, s.reversed = 95, true
			add("WebP lossless "+k.name, s)
		}
	}
	for _, k := range colorKinds {
		s := source{photometric: k.photometric, samples: k.samples, extras: k.extras, rows: 16, method: codec.LERC}
		s.lerc.Alpha = len(k.extras) > 0 && k.extras[len(k.extras)-1] == 2
		for _, bits := range []int{8, 16, 32} {
			s.bits, s.bigEndian = bits, bits == 16
			add(fmt.Sprintf("LERC %s %d", k.name, bits), s)
		}
		s.bits, s.bigEndian, s.float = 32, false, true
		add("LERC float "+k.name, s)
	}
	add("LERC double", source{photometric: 1, samples: 1, bits: 64, float: true, method: codec.LERC, tileWidth: 32})
	add("JPEG tables", source{
		photometric: 2, samples: 3, bits: 8, rows: 8, method: codec.JPEG, reversed: true,
		jpeg: codec.JPEGOptions{Quality: 60, CommonQuantTables: true, CommonHuffmanTables: true},
	})
	add("JPEG YCCK", source{photometric: 5, samples: 4, bits: 8, method: codec.JPEG, width: 150, height: 90, pixels: jpegYCCK(t, 150, 90)})
	add("YCbCr separate", source{photometric: 6, samples: 3, bits: 8, separate: true})
	add("YCbCr limits", source{photometric: 6, samples: 3, bits: 8, subX: 2, subY: 2, rows: 8, more: func(w *ifd.Writer, d *ifd.Directory) {
		w.SetRationals(d, 529, 0.2125, 0.7154, 0.0721)
		w.SetRationals(d, 532, 16, 235, 128, 240, 128, 240)
	}})
	s := rgb
	s.big = true
	add("BigTIFF", s)
	s.bigEndian, s.noRows, s.rows = true, true, 23
	add("BigTIFF big-endian", s)
	add("several", rgb, source{photometric: 1, samples: 1, bits: 8, width: 5, height: 9}, rgb)
	for id, value := range map[uint16]uint64{262: 9999, 279: 10, 339: 5} {
		add(fmt.Sprintf("tag %d is %d", id, value), source{photometric: 2, samples: 3, bits: 8, more: func(w *ifd.Writer, d *ifd.Directory) {
			w.SetIntegers(d, id, ifd.Long, value)
		}})
	}
	add("resources", source{photometric: 2, samples: 3, bits: 8, more: func(w *ifd.Writer, d *ifd.Directory) {
		d.Set(34377, ifd.Undefined, 28, []byte("8BIM\x04\x0d\x00\x00\x00\x00\x00\x04\x00\x00\x00\x1e8BIM\x04\x19\x00\x00\x00\x00\x00\x00"))
	}})
	add("metadata", source{photometric: 2, samples: 3, bits: 8, bigEndian: true, more: setTags})
	// NeXT: a full row, a part of a row, and runs.
	next := []byte{0x00}
	next = append(next, bytes.Repeat([]byte{0x1b}, 10)...)
	next = append(next, 0x40, 0, 3, 0, 2, 0xe4, 0x27, 0x3f, 0xc1)
	add("NeXT", source{photometric: 1, samples: 1, bits: 2, width: 37, height: 3, method: codec.NeXT, pixels: next})
	// ThunderScan: one value, runs, and small differences.
	thunder := []byte{0xc7, 0x05, 0x46, 0x9a, 0x04, 0x00, 0xc2, 0x01}
	add("ThunderScan", source{photometric: 1, samples: 1, bits: 4, width: 16, height: 1, method: codec.ThunderScan, pixels: thunder})
	names, err := filepath.Glob("testdata/*.tif")
	if err != nil || len(names) == 0 {
		t.Fatal("no files", err)
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, file{filepath.Base(name), data})
	}
	return list
}

// jpegYCCK returns a JPEG file with the color space YCCK.
//
// Parameters:
//   - width, height: the size in pixels.
func jpegYCCK(t testing.TB, width, height int) []byte {
	pixels := make([]byte, 4*width*height)
	for i := range pixels {
		pixels[i] = byte(128 + 120*math.Sin(float64(i%4)+float64(i)/50))
	}
	var b bytes.Buffer
	o := jpeg.EncodeOptions{
		Width: width, Height: height, Components: 4, InputColor: jpeg.ColorCMYK, ColorSpace: jpeg.ColorYCCK,
		Sampling: [][2]int{{1, 1}, {1, 1}, {1, 1}, {1, 1}},
	}
	e, err := jpeg.NewEncoder(&b, o)
	if err == nil {
		err = errors.Join(e.WriteRows(pixels, 4*width, height), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// setTags adds tags with metadata to an image.
func setTags(w *ifd.Writer, d *ifd.Directory) {
	for id, text := range map[uint16]string{
		269: "document", 270: "a comment", 271: "maker", 272: "model", 285: "page", 305: "software", 306: "2020:01:02 03:04:05",
		315: "artist", 316: "computer", 32781: "id", 33432: "copyright",
	} {
		d.SetText(id, text)
	}
	w.SetIntegers(d, 254, ifd.Long, 2)
	w.SetIntegers(d, 274, ifd.Short, 6)
	w.SetRationals(d, 282, 150)
	w.SetRationals(d, 283, 75)
	w.SetRationals(d, 286, 0.1)
	w.SetRationals(d, 287, 2)
	w.SetIntegers(d, 296, ifd.Short, 3)
	w.SetRationals(d, 318, 0.31, 0.32)
	w.SetRationals(d, 319, 0.6, 0.3, 0.2, 0.7, 0.1, 0.05)
	d.Set(700, ifd.Byte, 9, []byte("<x:xmp/> "))
	w.SetIntegers(d, 33723, ifd.Long, 0x0078021c, 0x6c656805, 0x00006f6c)
	d.Set(34118, ifd.Undefined, 5, []byte("12345"))

	exif := &ifd.Directory{}
	w.SetRationals(exif, 33434, 0.01)
	w.SetIntegers(exif, 34850, ifd.Short, 2)
	w.SetIntegers(exif, 34855, ifd.Short, 200, 400)
	exif.Set(36864, ifd.Undefined, 4, []byte("0230"))
	exif.SetText(36867, "2020:01:02 03:04:05")
	exif.SetText(42036, " a lens ")
	exif.SetText(50000, "not known")
	w.SetIntegers(d, 34665, ifd.Long, addDirectory(w, exif))
	gps := &ifd.Directory{}
	gps.Set(0, ifd.Byte, 4, []byte{2, 3, 0, 0})
	gps.SetText(1, "N")
	w.SetRationals(gps, 2, 48, 30, 12.345)
	w.SetIntegers(d, 34853, ifd.Long, addDirectory(w, gps))
}

// addDirectory writes a directory that is not in the list of the images. It returns its position.
func addDirectory(w *ifd.Writer, d *ifd.Directory) uint64 {
	// The new directory is the first one of its own file. Thus the positions are correct if the two files have the same length.
	other := ifd.NewWriter(true, false)
	other.Data = append(other.Data, make([]byte, (len(w.Data)+1)&^1-len(other.Data))...)
	size := len(w.Data)
	if err := other.Finish(d); err != nil {
		panic(err)
	}
	f, err := ifd.Open(other.Data)
	if err != nil {
		panic(err)
	}
	w.Data = append(w.Data, other.Data[size:]...)
	return f.First
}

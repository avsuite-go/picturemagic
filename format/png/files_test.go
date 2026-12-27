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

package png

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
)

// testFile is a file for the tests.
type testFile struct {
	name string
	data []byte
}

// piece returns a chunk with a correct checksum.
//
// Parameters:
//   - name: the name of the chunk.
//   - data: the contents.
func piece(name string, data ...byte) []byte {
	var b bytes.Buffer
	if err := writeChunk(&b, name, data); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// damage returns a chunk with a wrong checksum.
func damage(chunk []byte) []byte {
	chunk[len(chunk)-1] ^= 1
	return chunk
}

// deflate returns compressed data.
func deflate(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(data)
	w.Close()
	return b.Bytes()
}

// big returns numbers with 32 bits as bytes.
func big(numbers ...uint32) (data []byte) {
	for _, n := range numbers {
		data = binary.BigEndian.AppendUint32(data, n)
	}
	return data
}

// headerData returns the contents of the chunk IHDR.
func headerData(h header) []byte {
	interlaced, filter := byte(0), byte(0)
	if h.interlaced {
		interlaced = 1
	}
	if h.difference {
		filter = 64
	}
	return append(big(uint32(h.width), uint32(h.height)), byte(h.depth), h.colorType, 0, filter, interlaced)
}

// noise returns random filtered rows. Each filter occurs.
//
// Parameters:
//   - h: the header.
//   - limit: the number of different values of a byte. The value 0 permits all.
func noise(h header, limit int) (data []byte) {
	r := rand.New(rand.NewPCG(uint64(h.depth), uint64(h.colorType)))
	count := 0
	for _, p := range h.passes() {
		columns, rows := p.size(h.width, h.height)
		if columns == 0 {
			continue
		}
		up := make([]byte, h.rowSize(columns))
		for range rows {
			row, filtered := make([]byte, len(up)), make([]byte, len(up))
			for i := range row {
				if row[i] = byte(r.Uint32()); limit > 0 {
					row[i] %= byte(limit)
				}
			}
			filter := byte(count % filterCount)
			filterRow(filter, filtered, row, up, h.step())
			data = append(append(data, filter), filtered...)
			up = row
			count++
		}
	}
	return data
}

// assemble returns a file with the signature and the chunks.
func assemble(chunks ...[]byte) []byte { return append([]byte(signature), bytes.Join(chunks, nil)...) }

// simple returns a file with random pixels.
//
// Parameters:
//   - h: the header.
//   - chunks: the chunks before the pixels.
func simple(h header, chunks ...[]byte) []byte {
	limit := 0
	if h.colorType == typePalette && h.depth == 8 {
		limit = 200
	}
	all := append([][]byte{piece("IHDR", headerData(h)...)}, chunks...)
	return assemble(append(all, piece("IDAT", deflate(noise(h, limit))...), piece("IEND"))...)
}

// colorsFor returns a palette chunk for a depth.
func colorsFor(depth int) []byte {
	data := make([]byte, 3*min(200, 1<<depth))
	for i := range data {
		data[i] = byte(i * 37)
	}
	return piece("PLTE", data...)
}

// testProfile returns a small color profile with one tag. Its data are random, thus the compressed profile is not too short.
//
// Parameters:
//   - space: the color space with four letters.
func testProfile(space string) []byte {
	p := make([]byte, 144, 244)
	for r := rand.New(rand.NewPCG(1, 1)); len(p) < cap(p); {
		p = append(p, byte(r.Uint32()))
	}
	copy(p, big(uint32(len(p))))
	p[8] = 2
	copy(p[12:], "mntr"+space+"XYZ ")
	copy(p[36:], "acsp")
	copy(p[128:], append(big(1), append([]byte("text"), big(144, 100)...)...))
	return p
}

// compressedProfile returns the contents of the chunk iCCP.
func compressedProfile(profile []byte) []byte {
	return append([]byte("name\x00\x00"), deflate(profile)...)
}

// typeFiles returns files for each type, depth and order of the rows, and with and without transparent pixels.
func typeFiles() (list []testFile) {
	for _, t := range []struct {
		colorType uint8
		depths    []int
	}{{typeGray, []int{1, 2, 4, 8, 16}}, {typePalette, []int{1, 2, 4, 8}}, {typeRGB, []int{8, 16}}, {typeGrayAlpha, []int{8, 16}}, {typeRGBA, []int{8, 16}}} {
		for _, depth := range t.depths {
			for _, interlaced := range []bool{false, true} {
				for _, size := range [][2]int{{13, 11}, {1, 1}, {3, 2}, {8, 9}} {
					h := header{size[0], size[1], depth, t.colorType, interlaced, false}
					name := fmt.Sprintf("type %d depth %d size %d interlaced %v", t.colorType, depth, size, interlaced)
					var chunks [][]byte
					if t.colorType == typePalette {
						chunks = append(chunks, colorsFor(depth))
					}
					list = append(list, testFile{name, simple(h, chunks...)})
					switch t.colorType {
					case typeGray:
						chunks = append(chunks, piece("tRNS", 0, 1))
					case typeRGB:
						chunks = append(chunks, piece("tRNS", 0, 1, 0, 2, 0, 3))
					case typePalette:
						chunks = append(chunks, piece("tRNS", 0, 100))
					default:
						continue
					}
					list = append(list, testFile{name + " transparent", simple(h, chunks...)})
				}
			}
		}
	}
	return list
}

// metadataFiles returns files with chunks that are not necessary for the pixels, in correct and in wrong variants.
func metadataFiles() (list []testFile) {
	gray, color := header{2, 1, 8, typeGray, false, false}, header{2, 1, 8, typeRGB, false, false}
	add := func(name string, chunks ...[]byte) {
		list = append(list, testFile{name + " gray", simple(gray, chunks...)}, testFile{name + " color", simple(color, chunks...)})
	}
	gamma := func(v uint32) []byte { return piece("gAMA", big(v)...) }
	positions := func(change int32) []byte {
		data := []byte(nil)
		for _, v := range standardPoints {
			data = append(data, big(uint32(v+change))...)
		}
		return piece("cHRM", data...)
	}
	profile := func(space string) []byte { return piece("iCCP", compressedProfile(testProfile(space))...) }
	for _, v := range []uint32{0, 15, 16, 45455, 50000, 75000, 75001, 100000, 220000, 625000000, 625000001} {
		add(fmt.Sprint("gamma ", v), gamma(v))
	}
	add("gamma two times", gamma(45455), gamma(45455))
	add("gamma wrong size", piece("gAMA", 1, 2, 3))
	add("gamma wrong checksum", damage(gamma(100000)))
	for intent := range byte(5) {
		add(fmt.Sprint("intent ", intent), piece("sRGB", intent))
	}
	add("intent and gamma", piece("sRGB", 1), gamma(45455))
	add("intent and near gamma", piece("sRGB", 1), gamma(47000))
	add("intent and other gamma", piece("sRGB", 1), gamma(100000), gamma(45455))
	add("gamma and intent", gamma(100000), piece("sRGB", 1))
	add("two intents", piece("sRGB", 1), piece("sRGB", 1))
	add("positions", positions(0))
	add("other positions", positions(1000), gamma(50000))
	add("linear positions", positions(1000), gamma(100000))
	add("positions two times", positions(0), positions(0))
	add("positions and intent", positions(1000), piece("sRGB", 0))
	add("intent and near positions", piece("sRGB", 0), positions(100))
	add("intent and other positions", piece("sRGB", 0), positions(101))
	add("impossible positions", piece("cHRM", big(31270, 32900, 0, 0, 0, 0, 0, 0)...), gamma(50000))
	add("no white", piece("cHRM", big(31270, 0, 64000, 33000, 30000, 60000, 15000, 6000)...))
	add("white outside", piece("cHRM", big(80000, 10000, 64000, 33000, 30000, 60000, 15000, 6000)...))
	add("negative position", piece("cHRM", big(1<<31, 32900, 64000, 33000, 30000, 60000, 15000, 6000)...))
	add("profile for color", profile("RGB "))
	add("profile for gray", profile("GRAY"))
	add("two profiles", profile("GRAY"), profile("RGB "))
	add("profile and intent", profile("RGB "), piece("sRGB", 3))
	add("intent and profile", piece("sRGB", 3), profile("RGB "))
	add("profile and gamma", profile("GRAY"), gamma(100000))
	add("profile too short", piece("iCCP", compressedProfile(testProfile("RGB ")[:131])...), piece("sRGB", 1))
	add("profile not complete", piece("iCCP", compressedProfile(testProfile("RGB ")[:200])...), piece("sRGB", 1))
	add("profile with wrong tag", piece("iCCP", compressedProfile(bytes.Replace(testProfile("RGB "), []byte("text\x00"), []byte("text\x01"), 1))...), piece("sRGB", 1))
	add("profile with wrong checksum", damage(profile("RGB ")), piece("sRGB", 1))
	add("profile with end", piece("iCCP", compressedProfile(append(testProfile("RGB "), 1, 2, 3))...))
	add("resolution", piece("pHYs", append(big(2835, 2836), 1)...))
	add("resolution without unit", piece("pHYs", append(big(3, 2), 0)...))
	add("resolution other unit", piece("pHYs", append(big(3, 2), 7)...))
	add("resolution two times", piece("pHYs", append(big(3, 2), 1)...), piece("pHYs", append(big(4, 5), 1)...))
	add("offset", piece("oFFs", append(big(5, 1<<32-7), 0)...))
	add("page", piece("caNv", big(20, 30, 1, 1<<32-2)...))
	add("old page", piece("vpAg", append(big(20, 30), 0)...))
	add("old page other unit", piece("vpAg", append(big(20, 30), 1)...))
	for value := range byte(10) {
		add(fmt.Sprint("orientation ", value), piece("orNT", value))
	}
	add("orientation wrong checksum", damage(piece("orNT", 3)))
	add("background gray", piece("bKGD", 0, 77))
	add("background gray too large", piece("bKGD", 1, 77))
	add("background color", piece("bKGD", 0, 77, 0, 78, 0, 79))
	add("background color too large", piece("bKGD", 0, 77, 0, 78, 1, 79))
	add("time", piece("tIME", 7, 234, 12, 27, 1, 2, 3))
	add("impossible time", piece("tIME", 7, 234, 13, 27, 1, 2, 3))
	add("animation", piece("acTL", big(1, 0)...))
	exif := []byte("MM\x00*\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00")
	add("exif", piece("eXIf", exif...))
	add("exif with prefix", piece("eXIf", append([]byte("Exif\x00\x00"), exif...)...))
	add("exif with wrong prefix", piece("eXIf", append([]byte("MI"), exif...)...))
	add("old exif", piece("exIf", exif...))
	add("old exif with prefix", piece("exIf", append([]byte("Exif\x00\x00"), exif...)...))
	add("text", piece("tEXt", []byte("Comment\x00two\nlines")...), piece("tEXt", []byte("Title\x00a\x00b")...))
	add("text without value", piece("tEXt", []byte("Comment\x00")...), piece("tEXt", []byte("Empty")...), piece("tEXt", 0, 'a'))
	add("reserved names", piece("tEXt", []byte("width\x001")...), piece("tEXt", []byte("Version\x001")...), piece("tEXt", []byte("height\x001")...), piece("tEXt", []byte("a\x001")...))
	add("settings", piece("tEXt", []byte("density\x0030x40")...), piece("tEXt", []byte("Units\x00PixelsPerInch")...), piece("tEXt", []byte("gamma\x000.6")...),
		piece("tEXt", []byte("delay\x0030x40")...), piece("tEXt", []byte("dispose\x00previous")...), piece("tEXt", []byte("intent\x00Saturation")...), piece("tEXt", []byte("loop\x007")...))
	add("settings with resolution", piece("tEXt", []byte("Density\x0030x40")...), piece("pHYs", append(big(2835, 2836), 1)...), piece("tEXt", []byte("Units\x00PixelsPerInch")...))
	add("compressed text", piece("zTXt", append([]byte("Comment\x00\x00"), deflate([]byte("long text"))...)...))
	add("compressed text damaged", piece("zTXt", append([]byte("Comment\x00\x00"), deflate([]byte("long text"))[:9]...)...))
	add("compressed text other method", piece("zTXt", append([]byte("Comment\x00\x01"), deflate([]byte("long text"))...)...))
	add("compressed text long keyword", piece("zTXt", append(append(bytes.Repeat([]byte("k"), 80), 0, 0), deflate([]byte("long text"))...)...))
	add("text in all languages", piece("iTXt", []byte("Comment\x00\x00\x00de\x00Kommentar\x00gr\xc3\xbc\xc3\x9f")...))
	add("text in all languages compressed", piece("iTXt", append([]byte("Comment\x00\x01\x00de\x00Kommentar\x00"), deflate([]byte("gr\xc3\xbc\xc3\x9f"))...)...))
	add("text in all languages wrong checksum", damage(piece("iTXt", []byte("Comment\x00\x00\x00de\x00Kommentar\x00a")...)))
	add("text in all languages wrong method", piece("iTXt", []byte("Comment\x00\x00\x01de\x00Kommentar\x00a")...))
	add("text in all languages without text", piece("iTXt", []byte("Comment\x00\x00\x00de\x00Kommentar\x00")...))
	xmp := `<x/><?xpacket end="w"?>`
	add("xmp", piece("iTXt", []byte(keywordXMP+"\x00\x00\x00\x00\x00"+xmp+"garbage")...))
	add("xmp compressed", piece("iTXt", append([]byte(keywordXMP+"\x00\x01\x00\x00\x00"), deflate([]byte(xmp))...)...))
	raw := func(name, value string) []byte { return piece("tEXt", []byte(rawProfilePrefix+name+"\x00"+value)...) }
	add("raw profile", raw("iptc", "\niptc\n       5\n1c0278\n00FF01\n00"))
	add("raw profile too short", raw("iptc", "\niptc\n       9\n1c0278\n"))
	add("raw profile no size", raw("iptc", "\niptc\nabc\n1c0278\n"))
	add("raw profile exif", raw("APP1", "\nexif\n       8\n4d4d002a00000008\n"))
	add("raw profile photoshop", raw("8bim", "\n8bim\n      45\n3842494d03ed00000000001000480000000100010060000000010001"+"3842494d0404000000000005"+"1c02780000"+"\n"))
	add("chunk not known", piece("abCd", 1, 2, 3))

	noColors := assemble(piece("IHDR", headerData(color)...), piece("IDAT", deflate(noise(color, 0))...),
		piece("tIME", 7, 234, 12, 27, 1, 2, 3), piece("tEXt", []byte("Comment\x00after")...), piece("eXIf", exif...), gamma(100000),
		piece("bKGD", 0, 1, 0, 2, 0, 3), piece("orNT", 5), piece("PLTE", 1, 2, 3), piece("IEND"), []byte("other data"))
	list = append(list, testFile{"chunks after the pixels", noColors})

	indexed := header{4, 2, 2, typePalette, false, false}
	list = append(list,
		testFile{"palette background", simple(indexed, colorsFor(2), piece("bKGD", 3))},
		testFile{"palette background too large", simple(indexed, colorsFor(2), piece("bKGD", 4))},
		testFile{"palette background before", simple(indexed, piece("bKGD", 3), colorsFor(2))},
		testFile{"palette alpha before", simple(indexed, piece("tRNS", 3), colorsFor(2))},
		testFile{"palette alpha too long", simple(indexed, colorsFor(2), piece("tRNS", 1, 2, 3, 4, 5))},
		testFile{"palette alpha empty", simple(indexed, colorsFor(2), piece("tRNS"))},
		testFile{"palette too long", simple(indexed, colorsFor(3))},
		testFile{"palette gamma after", simple(indexed, colorsFor(2), gamma(100000))},
		testFile{"palette gamma before", simple(indexed, gamma(100000), colorsFor(2))},
		testFile{"palette with color", simple(color, colorsFor(3), piece("bKGD", 0, 1, 0, 2, 0, 3))},
		testFile{"palette with gray", simple(gray, colorsFor(3), gamma(100000))},
		testFile{"palette with color wrong size", simple(color, piece("PLTE", 1, 2, 3, 4))},
		testFile{"alpha before palette with color", simple(color, piece("tRNS", 0, 1, 0, 2, 0, 3), colorsFor(3))},
		testFile{"alpha too large", simple(gray, piece("tRNS", 1, 0))},
		testFile{"alpha with alpha", simple(header{2, 1, 8, typeRGBA, false, false}, piece("tRNS", 0, 1, 0, 2, 0, 3))},
		testFile{"empty chunks for pixels", split(color)},
	)
	for _, depth := range []int{1, 2, 4, 16} {
		list = append(list, testFile{fmt.Sprint("background with depth ", depth), simple(header{2, 1, depth, typeGray, false, false}, piece("bKGD", 0, 1))})
	}
	return list
}

// split returns a file with many chunks for the pixels. Some are empty.
func split(h header) []byte {
	all := [][]byte{piece("IHDR", headerData(h)...)}
	for i, b := range deflate(noise(h, 0)) {
		if all = append(all, piece("IDAT", b)); i%3 == 0 {
			all = append(all, piece("IDAT"))
		}
	}
	return assemble(append(all, piece("IEND"))...)
}

// damagedFiles returns files that a reader must refuse.
func damagedFiles() (list []testFile) {
	h, end := header{5, 3, 8, typeRGB, false, false}, piece("IEND")
	start, pixels, padding := piece("IHDR", headerData(h)...), deflate(noise(h, 0)), piece("tEXt", bytes.Repeat([]byte("t"), 40)...)
	good := assemble(start, padding, piece("IDAT", pixels...), end)
	change := func(position int, value byte) []byte {
		data := headerData(h)
		data[position] = value
		return assemble(piece("IHDR", data...), padding, piece("IDAT", pixels...), end)
	}
	wrongFilter := noise(h, 0)
	wrongFilter[0] = 5
	list = []testFile{
		{"signature only", []byte(signature)},
		{"wrong signature", append([]byte("\x89PNG\n\r\x1a\n"), good[8:]...)},
		{"no end", good[:len(good)-12]},
		{"part of the end", good[:len(good)-1]},
		{"half of the pixels", assemble(start, padding, piece("IDAT", pixels[:len(pixels)/2]...), end)},
		{"no pixels", assemble(start, padding, end)},
		{"empty pixels", assemble(start, padding, piece("IDAT"), end)},
		{"pixels not adjacent", assemble(start, piece("IDAT", pixels[:9]...), padding, piece("IDAT", pixels[9:]...), end)},
		{"no header", assemble(padding, start, piece("IDAT", pixels...), end)},
		{"two headers", assemble(start, start, padding, piece("IDAT", pixels...), end)},
		{"header checksum", assemble(damage(piece("IHDR", headerData(h)...)), padding, piece("IDAT", pixels...), end)},
		{"pixels checksum", assemble(start, padding, damage(piece("IDAT", pixels...)), end)},
		{"wrong filter", assemble(start, padding, piece("IDAT", deflate(wrongFilter)...), end)},
		{"no width", change(3, 0)},
		{"no height", change(7, 0)},
		{"large width", change(0, 0x80)},
		{"depth", change(8, 4)},
		{"type", change(9, 1)},
		{"compression", change(10, 1)},
		{"filter method", change(11, 1)},
		{"interlace method", change(12, 2)},
		{"name of a chunk", assemble(start, padding, piece("a1Cd"), piece("IDAT", pixels...), end)},
		{"critical chunk", assemble(start, padding, piece("ABCD"), piece("IDAT", pixels...), end)},
		{"size of a chunk", assemble(start, padding, []byte("\xff\xff\xff\xfftEXt"), piece("IDAT", pixels...), end)},
		{"orientation size", assemble(start, padding, piece("orNT", 1, 2), piece("IDAT", pixels...), end)},
		{"page size", assemble(start, padding, piece("caNv", 1, 2), piece("IDAT", pixels...), end)},
		{"old page size", assemble(start, padding, piece("vpAg", 1, 2), piece("IDAT", pixels...), end)},
		{"page size after", assemble(start, padding, piece("IDAT", pixels...), piece("caNv", 1, 2), end)},
	}
	indexed := header{4, 2, 2, typePalette, false, false}
	small := colorsFor(1)
	list = append(list,
		testFile{"no palette", simple(indexed, padding)},
		testFile{"empty palette", simple(indexed, padding, piece("PLTE"))},
		testFile{"palette size", simple(indexed, padding, piece("PLTE", 1, 2, 3, 4))},
		testFile{"two palettes", simple(indexed, colorsFor(2), colorsFor(2))},
		testFile{"index outside of the palette", simple(indexed, small, padding)})
	return list
}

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

package metadata_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg"
	_ "github.com/avsuite-go/picturemagic/format/png"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// entry is a tag for a test profile. The value is a slice of numbers, a text, or a directory.
type entry struct {
	number int
	format int
	value  any
}

// directory is a list of tags, and the directory after it.
type directory struct {
	entries []entry
	next    *directory
}

// rational is a fraction.
type rational [2]uint32

// profile returns an Exif profile.
//
// Parameters:
//   - order: the order of the bytes.
//   - d: the first directory.
func profile(order binary.AppendByteOrder, d directory) []byte {
	b := []byte("MM")
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		b = []byte("II")
	}
	b = order.AppendUint32(order.AppendUint16(b, 42), 8)
	return append([]byte("Exif\x00\x00"), d.append(order, b)...)
}

// append adds the directory and its values to a profile.
func (d directory) append(order binary.AppendByteOrder, b []byte) []byte {
	put := order.(binary.ByteOrder)
	b = order.AppendUint16(b, uint16(len(d.entries)))
	start := len(b)
	b = append(b, make([]byte, 12*len(d.entries)+4)...)
	for i, e := range d.entries {
		count, value := 1, []byte(nil)
		add := func(n int, part func(i int)) {
			count = n
			for i := range n {
				part(i)
			}
		}
		var child *directory
		switch v := e.value.(type) {
		case string:
			count, value = len(v), []byte(v)
		case []uint16:
			add(len(v), func(i int) { value = order.AppendUint16(value, v[i]) })
		case []uint32:
			add(len(v), func(i int) { value = order.AppendUint32(value, v[i]) })
		case []rational:
			add(len(v), func(i int) { value = order.AppendUint32(order.AppendUint32(value, v[i][0]), v[i][1]) })
		case []float32:
			add(len(v), func(i int) { value = order.AppendUint32(value, math.Float32bits(v[i])) })
		case []float64:
			add(len(v), func(i int) { value = order.AppendUint64(value, math.Float64bits(v[i])) })
		case directory:
			child, value = &v, make([]byte, 4)
		}
		field := b[start+12*i:]
		put.PutUint16(field, uint16(e.number))
		put.PutUint16(field[2:], uint16(e.format))
		put.PutUint32(field[4:], uint32(count))
		switch {
		case child != nil:
			put.PutUint32(field[8:], uint32(len(b)))
			b = child.append(order, b)
		case len(value) <= 4:
			copy(field[8:], value)
		default:
			put.PutUint32(field[8:], uint32(len(b)))
			b = append(append(b, value...), make([]byte, len(value)&1)...)
		}
	}
	if d.next != nil {
		put.PutUint32(b[start+12*len(d.entries):], uint32(len(b)))
		b = d.next.append(order, b)
	}
	return b
}

// camera is a directory with all kinds of values.
var camera = directory{entries: []entry{
	{0x0100, 3, []uint16{100}},
	{0x0101, 4, []uint32{100}},
	{0x010f, 2, "Camera\x00"},
	{0x0110, 2, "Two\x00parts\xe9\n"},
	{0x0112, 3, []uint16{6}},
	{0x011a, 5, []rational{{3005, 10}}},
	{0x011b, 5, []rational{{150, 1}}},
	{0x0128, 3, []uint16{2}},
	{0x013e, 5, []rational{{3127, 10000}, {329, 1000}}},
	{0x013f, 5, []rational{{64, 100}, {33, 100}, {21, 100}, {71, 100}, {15, 100}, {6, 100}}},
	{0x9999, 3, []uint16{7}},
	{0x8769, 4, directory{entries: []entry{
		{0x829a, 5, []rational{{1, 125}}},
		{0x9000, 7, "0232"},
		{0x9101, 1, "\x01\x02\x03A"},
		{0x9201, 10, []rational{{0xffffffff, 3}}},
		{0x9207, 6, "\xff\x02"},
		{0x9214, 3, []uint16{1, 2, 3, 65535}},
		{0x9286, 7, "ASCII\x00\x00\x00comment"},
		{0x9290, 8, []uint16{0xfffe}},
		{0x9400, 11, []float32{0.1, 1e10}},
		{0x9401, 12, []float64{0.1, 1e300}},
		{0x9402, 9, []uint32{0xffffffff, 5}},
		{0xa002, 4, []uint32{100}},
		{0xa003, 3, []uint16{100}},
		{0xa005, 4, directory{entries: []entry{{1, 2, "R98\x00"}}}},
		{0xa500, 5, []rational{{22, 10}}},
	}}},
	{0x8825, 4, directory{entries: []entry{
		{0, 1, "\x02\x03\x00\x00"},
		{1, 2, "N\x00"},
		{2, 5, []rational{{52, 1}, {30, 1}, {1234, 100}}},
		{6, 5, []rational{{12, 1}, {13, 2}}},
		{7, 5, []rational{{1, 1}, {2, 1}, {3, 1}}},
	}}},
}, next: &directory{entries: []entry{{0x0103, 3, []uint16{6}}, {0x011a, 5, []rational{{72, 1}}}, {0x0112, 3, []uint16{3}}}}}

// xmp is an XMP profile.
const xmp = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/">
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" tiff:Make="attribute">
<tiff:Orientation>8</tiff:Orientation><tiff:XResolution>7205/100</tiff:XResolution><tiff:YResolution>96</tiff:YResolution>
<tiff:ResolutionUnit>3</tiff:ResolutionUnit><dc:format>image/jpeg &amp; more</dc:format><dc:format>second</dc:format>
<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Title</rdf:li></rdf:Alt></dc:title>
<dc:subject><rdf:Bag><rdf:li>a</rdf:li></rdf:Bag></dc:subject>
<exif:ColorSpace>1</exif:ColorSpace>
<xmpMM:DerivedFrom><stRef:instanceID>one</stRef:instanceID><stRef:documentID>two</stRef:documentID>
</xmpMM:DerivedFrom></rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`

// photoshop returns a profile of Photoshop with a resolution and an Exif profile.
func photoshop() []byte {
	resource := func(id uint16, data []byte) []byte {
		b := append(binary.BigEndian.AppendUint16([]byte("8BIM"), id), 0, 0)
		return append(append(binary.BigEndian.AppendUint32(b, uint32(len(data))), data...), make([]byte, len(data)&1)...)
	}
	b := resource(0x03ed, []byte{0, 200, 0x80, 0, 0, 1, 0, 1, 0, 100, 0, 0, 0, 1, 0, 1})
	b = append(b, resource(0x0422, profile(binary.BigEndian, directory{entries: []entry{{0x0112, 3, []uint16{5}}}}))...)
	return append(b, resource(0x0404, []byte("\x1c\x02\x05\x00\x05title\x1c\x02\x19\x00\x03one\x1c\x02\x19\x00\x03two"))...)
}

// picture returns a small image with profiles.
func picture(t testing.TB, profiles map[string][]byte) *raster.Image {
	t.Helper()
	m, err := raster.New(9, 7, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range profiles {
		m.Profiles.Set(name, data)
	}
	return m
}

// file returns a JPEG file with the profiles, without the changes of [metadata.Store].
func file(t testing.TB, profiles map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := format.Find("JPEG").Encode(&b, []*raster.Image{picture(t, profiles)}, &format.EncodeOptions{Name: "JPEG"}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// cases returns the profiles for the tests.
func cases() map[string]map[string][]byte {
	some := func(entries ...entry) []byte { return profile(binary.BigEndian, directory{entries: entries}) }
	long := func(entries ...entry) []byte { return some(entry{0x8769, 4, directory{entries: entries}}) }
	return map[string]map[string][]byte{
		"none":           {},
		"little endian":  {"exif": profile(binary.LittleEndian, camera)},
		"big endian":     {"exif": profile(binary.BigEndian, camera)},
		"XMP":            {"xmp": []byte(xmp)},
		"XMP and Exif":   {"xmp": []byte(xmp), "exif": some(entry{0x0112, 3, []uint16{3}})},
		"Photoshop":      {"8bim": photoshop()},
		"one resolution": {"exif": some(entry{0x011a, 5, []rational{{72, 1}}})},
		"no unit":        {"exif": some(entry{0x011a, 5, []rational{{72, 1}}}, entry{0x011b, 5, []rational{{72, 0}}})},
		"centimeter": {"exif": some(entry{0x011a, 5, []rational{{72, 1}}}, entry{0x011b, 5, []rational{{72, 1}}},
			entry{0x0128, 3, []uint16{3}})},
		"orientation 9":   {"exif": some(entry{0x0112, 3, []uint16{0}})},
		"long values":     {"exif": some(entry{0x0112, 4, []uint32{8}}, entry{0x0128, 4, []uint32{2}})},
		"wrong white":     {"exif": some(entry{0x013e, 5, []rational{{1, 1}, {1, 1}}})},
		"wrong gamma":     {"exif": long(entry{0xa500, 5, []rational{{0, 1}}})},
		"end of the data": {"exif": append(some(entry{0x010f, 2, "Camera"}, entry{0x0110, 2, "Model"})[:44], 0)},
		"many numbers":    {"exif": some(entry{0x0123, 3, make([]uint16, 3000)})},
	}
}

// TestLoadReference compares the metadata of a file with the C program.
func TestLoadReference(t *testing.T) {
	magick := reftest.Find(t)
	for name, profiles := range cases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := file(t, profiles)
			got, err := format.Decode(data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			magick.SameMetadata(t, got[0], data, "JPEG")
			reftest.Same(t, got, magick.Read(t, data, "JPEG"), 0)
		})
	}
}

// TestStoreReference compares the profiles in a written file with the C program.
func TestStoreReference(t *testing.T) {
	magick := reftest.Find(t)
	for name, profiles := range cases() {
		for _, s := range [][2]string{{}, {"orient", "BottomLeft"}, {"density", "118.25x93.1"}} {
			t.Run(name+" "+s[0], func(t *testing.T) {
				t.Parallel()
				data := file(t, profiles)
				images, err := format.Decode(data, "", nil)
				if err != nil {
					t.Fatal(err)
				}
				m, args := images[0], []string{"JPEG:-"}
				switch s[0] {
				case "orient":
					m.Orientation = raster.BottomLeft
				case "density":
					m.Resolution = raster.Resolution{X: 118.25, Y: 93.1, Unit: m.Resolution.Unit}
				}
				switch s[0] {
				case "":
				case "orient":
					args = append(args, "-orient", s[1])
				default:
					args = append(args, "-set", s[0], s[1])
				}
				var got bytes.Buffer
				if err := format.Encode(&got, images, "JPEG", nil); err != nil {
					t.Fatal(err)
				}
				if want := magick.Run(t, data, append(args, "JPEG:-")...); !bytes.Equal(got.Bytes(), want) {
					t.Errorf("different files\n%.900q\nthe C program has\n%.900q", got.Bytes(), want)
				}
			})
		}
	}
}

// TestSettings makes sure that the settings "exif:sync-image" and "tiff:sync-image" select the source of the values.
func TestSettings(t *testing.T) {
	data := file(t, cases()["XMP and Exif"])
	for want, off := range map[raster.Orientation][]string{raster.BottomRight: nil, raster.LeftBottom: {"exif:sync-image"},
		raster.OrientationUnknown: {"exif:sync-image", "tiff:sync-image"}} {
		var o format.DecodeOptions
		for _, name := range off {
			o.Defines.Set(name, "false")
		}
		images, err := format.Decode(data, "", &o)
		if err != nil {
			t.Fatal(err)
		}
		if got := images[0].Orientation; got != want {
			t.Errorf("without %q the orientation is %v, not %v", off, got, want)
		}
	}
}

// TestPropertyReference compares single properties with the C program.
func TestPropertyReference(t *testing.T) {
	magick := reftest.Find(t)
	data := file(t, map[string][]byte{"exif": profile(binary.LittleEndian, camera), "iptc": []byte("\x1c\x02\x05\x00\x05title" +
		"\x1c\x02\x19\x00\x03one\x1c\x02\x19\x00\x03two")})
	images, err := format.Decode(data, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := metadata.Store(images[0]) // The C program also changes the profiles before it writes the text.
	for _, name := range []string{"exif:Orientation", "EXIF:make", "exif:GPSLatitude", "exif:XResolution", "exif:unknown",
		"exif:PixelXDimension", "iptc:2:5", "IPTC:2:25", "iptc:2:7", "iptc:2", "other:name", "exif:Gamma"} {
		got, _ := metadata.Property(m, name)
		if want := string(magick.Run(t, data, "JPEG:-", "-format", "%["+name+"]", "info:-")); got != want {
			t.Errorf("%s is %q, the C program has %q", name, got, want)
		}
	}
}

// FuzzLoad makes sure that no profile stops the program.
func FuzzLoad(f *testing.F) {
	for _, profiles := range cases() {
		f.Add(profiles["exif"], profiles["xmp"], profiles["8bim"])
	}
	f.Fuzz(func(t *testing.T, exif, xmp, resources []byte) {
		m := picture(t, nil)
		m.SetProfile("exif", exif)
		m.SetProfile("xmp", xmp)
		m.SetProfile("8bim", resources)
		metadata.Load(m, true, true)
		before := fmt.Sprint(m.Profiles)
		metadata.Load(metadata.Store(m), true, true)
		if fmt.Sprint(m.Profiles) != before {
			t.Error("the profiles of the source image are different")
		}
	})
}

// BenchmarkLoad measures the time for a usual Exif profile.
func BenchmarkLoad(b *testing.B) {
	data := profile(binary.LittleEndian, camera)
	for b.Loop() {
		m := raster.Image{}
		m.Profiles.Set("exif", data)
		metadata.Load(&m, true, true)
	}
}

// BenchmarkPath measures the conversion of a path with 1000 knots to an SVG image.
func BenchmarkPath(b *testing.B) {
	m := picture(b, map[string][]byte{"8bim": reftest.Resource(2000, "", reftest.Path(make([]reftest.Knot, 1000)))})
	for b.Loop() {
		metadata.Property(m, metadata.ClippingPath+"#1")
	}
}

// FuzzPath makes sure that damaged paths do not stop the program.
func FuzzPath(f *testing.F) {
	f.Add(reftest.Paths(), "1999,2998:#1")
	f.Add(reftest.Paths(), "1999,2998:#2\nPS")
	f.Fuzz(func(t *testing.T, profile []byte, key string) {
		m := picture(t, map[string][]byte{"8bim": profile})
		metadata.Property(m, "8BIM:"+key)
		metadata.MovePaths(&m.Metadata, 9, 7, geometry.Rect{Width: 3, Height: 90, X: -4, Y: 2})
	})
}

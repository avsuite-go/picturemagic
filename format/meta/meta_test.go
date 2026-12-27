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

package meta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestReadReference compares the reader with the C program.
func TestReadReference(t *testing.T) {
	program := reftest.Find(t)
	data := reftest.Profile("virtual/sRGB")
	for _, name := range []string{"ICC", "ICM"} {
		for _, background := range []string{"white", "rgba(10,20,30,0.5)"} {
			o := &format.DecodeOptions{}
			o.Defines.Set("background", background)
			got, err := format.Decode(data, name, o)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, program.Read(t, data, name, "-background", background), 0)
			program.SameMetadata(t, got[0], data, name)
		}
	}
}

// TestCopy makes sure that the reader and the writer do not change the profile.
func TestCopy(t *testing.T) {
	data := reftest.Profile("virtual/Lab4")
	images, err := format.Decode(data, "ICM", nil)
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	if err := format.Encode(&file, images, "ICC", nil); err != nil || !bytes.Equal(file.Bytes(), data) {
		t.Errorf("%d bytes, not %d: %v", file.Len(), len(data), err)
	}
}

// TestErrors examines an image without a profile, and a color that is not correct.
func TestErrors(t *testing.T) {
	m, err := raster.New(1, 1, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{m}, "ICC", nil); !errors.Is(err, ErrMissing) {
		t.Errorf("the error is %v", err)
	}
	for name, data := range map[string]string{"8BIMTEXT": "\n2#5=\"a\"", "8BIMWTEXT": "2", "APP1JPEG": "\xff\xd8\xff\xda"} {
		if _, err := format.Decode([]byte(data), name, nil); err == nil {
			t.Errorf("%s: the reader accepts %q", name, data)
		}
	}
	o := &format.DecodeOptions{}
	o.Defines.Set("background", "no color")
	if _, err := format.Decode([]byte("x"), "ICC", o); err == nil {
		t.Error("the reader accepts a color that is not correct")
	}
}

// words are the parts of random text files.
var words = []string{"8BIM", "8bim", "#", "=", `"`, "&amp;", "&quot;", "&APOS;", "&#65;", "&#1234;", "&#0;", "&#-5;", "&# 7;", "&#6x;", "&", "\n",
	"\n8BIM#1028=\"IPTC\"\n", "\n8BIM#1061#nm=\"q\"\n", "2#5#Image Name=\"a b\"\n", "2#80=\"x\"\n", "255#7=\"z\"\n", "1028", "12", " ", "abc",
	"\x00", "\xe9", "3#", "#x", `=""`, "\t"}

// randomText returns a text for the readers, with errors.
func randomText(r *rand.Rand) []byte {
	var text strings.Builder
	for range 1 + r.IntN(14) {
		text.WriteString(words[r.IntN(len(words))])
	}
	return []byte(text.String())
}

// wide returns a text with characters of 16 bits. The high bits of some characters are not 0.
func wide(r *rand.Rand, text []byte) []byte {
	var result []byte
	for _, c := range text {
		result = append(result, c, byte(max(r.IntN(8), 5)-5))
	}
	return append(result, []string{"", "\xff\xff2\x00", "q"}[r.IntN(3)]...)
}

// randomIPTC returns IPTC records, with errors.
func randomIPTC(r *rand.Rand) []byte {
	var data []byte
	if r.IntN(3) == 0 {
		data = append(data, "ab\x1c\x03\x1c\x02\x07"[:1+r.IntN(7)]...)
	}
	for range r.IntN(5) {
		value := []byte("a&\"\x00\xe9\x1c")[r.IntN(6):]
		switch r.IntN(8) {
		case 0:
			data = append(data, value...)
		case 1:
			data = append(binary.BigEndian.AppendUint32(append(data, iptcMark, 2, 0, 0x80), uint32(len(value))), value...)
		default:
			number := []byte{0, 0, 5, 80, 100, 201, 219}[r.IntN(7)]
			data = append(binary.BigEndian.AppendUint16(append(data, iptcMark, 2, number), uint16(len(value))), value...)
		}
	}
	return data[:max(len(data)-max(r.IntN(8)-3, 0), 0)]
}

// randomResources returns a profile of Photoshop, with errors.
func randomResources(r *rand.Rand) []byte {
	var data []byte
	for range r.IntN(4) {
		data = append(data, []string{"", "", "", "8", "88BIx", "zz"}[r.IntN(6)]...)
		name := []string{"\x00\x00", "\x01n", "\x02nm\x00", "\x03a\x00b"}[r.IntN(4)]
		data = binary.BigEndian.AppendUint16(append(data, signature...), []uint16{iptcResource, iptcResource, thumbnailResource, 1061, 40000}[r.IntN(5)])
		contents := randomIPTC(r)
		data = append(binary.BigEndian.AppendUint32(append(data, name...), uint32(len(contents))), contents...)
		if len(contents)&1 != 0 && r.IntN(5) > 0 {
			data = append(data, 0)
		}
	}
	return data[:max(len(data)-max(r.IntN(12)-6, 0), 0)]
}

// convert reads a file and writes it in a different format.
func convert(data []byte, from, to string) ([]byte, error) {
	images, err := format.Find(from).Read(data, nil)
	if err != nil {
		return nil, err
	}
	var file bytes.Buffer
	err = format.Encode(&file, images, to, nil)
	return file.Bytes(), err
}

// TestConvertReference compares conversions of random files with the C program.
func TestConvertReference(t *testing.T) {
	program := reftest.Find(t)
	r := rand.New(rand.NewPCG(1, 2))
	for range 40 {
		text, resources, records := randomText(r), randomResources(r), randomIPTC(r)
		for _, c := range []struct {
			from, to string
			data     []byte
		}{
			{"8BIMTEXT", "8BIM", text}, {"8BIMWTEXT", "8BIM", wide(r, text)}, {"8BIM", "8BIMTEXT", resources}, {"8BIM", "IPTCTEXT", resources},
			{"8BIM", "IPTC", resources}, {"IPTC", "IPTC", records},
		} {
			if len(c.data) == 0 { // The C program does not read an empty file from the standard input.
				continue
			}
			got, failure := convert(c.data, c.from, c.to)
			want, err := program.Try(c.data, c.from+":-", c.to+":-")
			if (failure == nil) != (err == nil) || !bytes.Equal(got, want) {
				t.Errorf("%s to %s of %q: %q (%v), the C program gives %q (%v)", c.from, c.to, c.data, got, failure, want, err)
			}
		}
	}
}

// TestText changes a profile to text and back.
func TestText(t *testing.T) {
	const text = "8BIM#1061=\"a&#0;&quot;\"\n8BIM#1028#name=\"IPTC\"\n2#80#Byline=\"R&amp;D\"\n2#219#Custom Field 20=\"\"\n"
	profile, err := convert([]byte(text), "8BIMTEXT", "8BIM")
	const want = "8BIM\x04\x25\x00\x00\x00\x00\x00\x03a\x00\"\x008BIM\x04\x04\x04name\x00\x00\x00\x00\x0d\x1c\x02\x50\x00\x03R&D\x1c\x02\xdb\x00\x00\x00"
	if err != nil || string(profile) != want {
		t.Errorf("%q, not %q: %v", profile, want, err)
	}
	if got, err := convert(profile, "8BIM", "8BIMTEXT"); err != nil || string(got) != text {
		t.Errorf("%q, not %q: %v", got, text, err)
	}
}

// TestJPEG puts a profile in a JPEG file.
func TestJPEG(t *testing.T) {
	o := &format.DecodeOptions{IPTC: []byte("\x1c\x02\x05\x00\x00")}
	images, err := format.Find("APP1JPEG").Read([]byte("\xff\xd8\xff\xe0\x00\x04ab\xff\xed\x00\x04cd\xff\xda\x00\x02data"), o)
	if err != nil {
		t.Fatal(err)
	}
	const want = "\xff\xd8\xff\xe0\x00\x04ab\xff\xed\x00\x16Photoshop 3.0\x00\x1c\x02\x05\x00\x00\x00\xff\xda\x00\x02data"
	if got, _ := images[0].Profiles.Get("app1"); string(got) != want {
		t.Errorf("%q, not %q", got, want)
	}
	if _, err := format.Find("APP1JPEG").Read([]byte("no JPEG"), o); !errors.Is(err, ErrEmbed) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzConvert makes sure that damaged files do not stop the program.
func FuzzConvert(f *testing.F) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 5 {
		f.Add(randomText(r))
		f.Add(wide(r, randomText(r)))
		f.Add(randomResources(r))
		f.Add(randomIPTC(r))
	}
	f.Add([]byte("\xff\xd8\xff\xe0\x00\x04ab\xff\xed\x00\x04cd\xff\xda\x00\x02data"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, c := range coders {
			images, err := format.Find(c.name).Read(slices.Clone(data), &format.DecodeOptions{IPTC: []byte("ab")})
			if err != nil {
				continue
			}
			for _, to := range coders {
				if to.write != nil {
					format.Encode(&bytes.Buffer{}, images, to.name, nil)
				}
			}
		}
	})
}

// BenchmarkText measures a profile with 1000 records in the two directions.
func BenchmarkText(b *testing.B) {
	text := []byte("8BIM#1028=\"IPTC\"\n" + strings.Repeat("2#80#Byline=\"The name &amp; the address&#10;\"\n", 1000))
	profile, err := convert(text, "8BIMTEXT", "8BIM")
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct {
		from, to string
		data     []byte
	}{{"8BIMTEXT", "8BIM", text}, {"8BIM", "8BIMTEXT", profile}} {
		b.Run(c.from, func(b *testing.B) {
			b.SetBytes(int64(len(c.data)))
			for b.Loop() {
				if _, err := convert(c.data, c.from, c.to); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

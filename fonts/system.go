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

package fonts

import (
	"bufio"
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// This file finds the fonts of the system. ImageMagick uses the library Fontconfig for this. The names, the styles and the weights are the
// same as those of Fontconfig for usual fonts. To save time, the functions read only the tables with the names, and not the full files.

// directories returns the directories for fonts of the operating system.
func directories() []string {
	home, _ := os.UserHomeDir()
	below := func(names ...string) string {
		if home == "" {
			return ""
		}
		return filepath.Join(append([]string{home}, names...)...)
	}
	switch runtime.GOOS {
	case "windows":
		return []string{filepath.Join(os.Getenv("SystemRoot"), "Fonts"), below("AppData", "Local", "Microsoft", "Windows", "Fonts")}
	case "darwin":
		return []string{"/System/Library/Fonts", "/Library/Fonts", below("Library", "Fonts")}
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = below(".local", "share")
	}
	if data != "" {
		data = filepath.Join(data, "fonts")
	}
	return []string{"/usr/share/fonts", "/usr/local/share/fonts", "/usr/X11R6/lib/X11/fonts", data, below(".fonts")}
}

// maxFiles is the largest number of files that the port examines.
const maxFiles = 1 << 16

// systemFonts returns the fonts in some directories and in the directories below them.
//
// Parameters:
//   - directories: the directories. An empty name has no effect.
func systemFonts(directories []string) []*Font {
	var paths []string
	for _, directory := range directories {
		if directory == "" {
			continue
		}
		_ = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf", ".ttc", ".otc", ".pfa", ".pfb", ".t1":
				paths = append(paths, path)
			}
			if len(paths) >= maxFiles {
				return filepath.SkipAll
			}
			return nil
		})
	}
	found := make([][]*Font, len(paths))
	parallel.Rows(len(paths), func(from, to int) {
		for i := from; i < to; i++ {
			found[i] = describe(paths[i])
		}
	})
	return slices.Concat(found...)
}

// describe returns the fonts in a file. The result is nil if the file is damaged.
func describe(path string) []*Font {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	var start [12]byte
	if _, err := file.ReadAt(start[:], 0); err != nil {
		return nil
	}
	offsets := []uint32{0}
	switch tag := string(start[:4]); tag {
	case "ttcf":
		count := min(binary.BigEndian.Uint32(start[8:]), 256)
		table, err := section(file, 12, int(count)*4)
		if err != nil {
			return nil
		}
		offsets = offsets[:0]
		for i := range count {
			offsets = append(offsets, binary.BigEndian.Uint32(table[i*4:]))
		}
	case "\x00\x01\x00\x00", "OTTO", "true":
	default:
		if f := describeType1(file); f != nil {
			f.finish(path, 0)
			return []*Font{f}
		}
		return nil
	}
	var fonts []*Font
	for i, offset := range offsets {
		if f := describeTables(file, int64(offset)); f != nil {
			f.finish(path, i)
			fonts = append(fonts, f)
		}
	}
	return fonts
}

// widths has the names of the widths for the numbers in a font file, from narrow to wide.
var widths = []string{
	"ultracondensed", "extracondensed", "condensed", "semicondensed", "normal", "semiexpanded", "expanded", "extraexpanded",
	"ultraexpanded",
}

// finish sets the values that do not depend on the format of the file.
//
// Parameters:
//   - path: the name of the file.
//   - index: the number of the font in the file.
func (f *Font) finish(path string, index int) {
	if f.Name == "" {
		f.Name = f.Family
		if f.Description != "" && !strings.EqualFold(f.Description, "Regular") {
			f.Name += " " + f.Description
		}
	}
	f.Name = strings.ReplaceAll(f.Name, " ", "-")
	f.Description, f.Glyphs, f.Index, f.Source = "", path, index, "System Fonts"
}

// maxTable is the largest size of a table that the port reads.
const maxTable = 1 << 22

// section reads a part of a file.
//
// Parameters:
//   - file: the file.
//   - offset, length: the position and the length in bytes.
func section(file io.ReaderAt, offset int64, length int) ([]byte, error) {
	if length > maxTable {
		return nil, io.ErrUnexpectedEOF
	}
	data := make([]byte, length)
	if _, err := file.ReadAt(data, offset); err != nil {
		return nil, err
	}
	return data, nil
}

// describeTables reads the names of a TrueType or OpenType font. The field [Font.Description] gets the name of the style. The result is
// nil if the font has no family.
//
// Parameters:
//   - file: the file.
//   - offset: the position of the list of the tables.
func describeTables(file io.ReaderAt, offset int64) *Font {
	header, err := section(file, offset, 12)
	if err != nil {
		return nil
	}
	list, err := section(file, offset+12, int(binary.BigEndian.Uint16(header[4:]))*16)
	if err != nil {
		return nil
	}
	table := func(tag string) []byte {
		for entry := range slices.Chunk(list, 16) {
			if string(entry[:4]) == tag {
				data, _ := section(file, int64(binary.BigEndian.Uint32(entry[8:])), int(binary.BigEndian.Uint32(entry[12:])))
				return data
			}
		}
		return nil
	}
	names := readNames(table("name"))
	f := &Font{Name: names.first(4), Family: names.first(16, 1), Description: names.first(17, 2), Style: "normal", Stretch: "normal", Weight: 400}
	if f.Family == "" {
		return nil
	}
	italic := false
	if head := table("head"); len(head) >= 46 {
		style := binary.BigEndian.Uint16(head[44:])
		if italic = style&2 != 0; style&1 != 0 {
			f.Weight = 700
		}
	}
	if os2 := table("OS/2"); len(os2) >= 64 {
		if weight := int(binary.BigEndian.Uint16(os2[4:])); weight > 0 {
			if weight < 10 {
				weight *= 100
			}
			f.Weight = max(100, min(weight/100*100, 900))
		}
		if width := int(binary.BigEndian.Uint16(os2[6:])); width >= 1 && width <= len(widths) {
			f.Stretch = widths[width-1]
		}
		italic = binary.BigEndian.Uint16(os2[62:])&0x201 != 0
	}
	if italic {
		f.Style = "italic"
	}
	if strings.Contains(strings.ToLower(f.Description), "oblique") {
		f.Style = "oblique"
	}
	return f
}

// nameTable has the names of a font by their numbers.
type nameTable map[uint16]string

// first returns the first name that the font has.
func (n nameTable) first(numbers ...uint16) string {
	for _, number := range numbers {
		if n[number] != "" {
			return n[number]
		}
	}
	return ""
}

// readNames reads the table "name" of a font. It prefers English names in Unicode.
func readNames(data []byte) nameTable {
	if len(data) < 6 {
		return nil
	}
	names, ranks := nameTable{}, map[uint16]int{}
	texts := data[min(int(binary.BigEndian.Uint16(data[4:])), len(data)):]
	count := min(int(binary.BigEndian.Uint16(data[2:])), (len(data)-6)/12)
	for entry := range slices.Chunk(data[6:6+count*12], 12) {
		field := func(i int) uint16 { return binary.BigEndian.Uint16(entry[i*2:]) }
		start, length := int(field(5)), int(field(4))
		if start+length > len(texts) {
			continue
		}
		text, rank := texts[start:start+length], 0
		switch platform, language := field(0), field(2); {
		case platform == 3 && language == 0x409:
			rank = 4
		case platform == 0:
			rank = 3
		case platform == 1 && field(1) == 0 && language == 0:
			rank = 2
		case platform == 3:
			rank = 1
		default:
			continue
		}
		number := field(3)
		if rank <= ranks[number] {
			continue
		}
		value := string(text)
		if rank != 2 {
			units := make([]uint16, length/2)
			for i := range units {
				units[i] = binary.BigEndian.Uint16(text[i*2:])
			}
			value = string(utf16.Decode(units))
		}
		if value = strings.TrimSpace(value); value != "" {
			names[number], ranks[number] = value, rank
		}
	}
	return names
}

// type1Entry agrees with a line in the header of a Type 1 font, such as "/FamilyName (Utopia) readonly def".
var type1Entry = regexp.MustCompile(`/(FullName|FamilyName|Weight|ItalicAngle)\s*(?:\(([^\r\n]*)\)|([-+.\d]+))`)

// describeType1 reads the names of a Type 1 font. The result is nil if the file has a different format.
func describeType1(file io.ReaderAt) *Font {
	header := bufio.NewReader(io.NewSectionReader(file, 0, 1<<14))
	if start, _ := header.Peek(6); len(start) == 6 && start[0] == 0x80 {
		header.Discard(6)
	}
	if start, _ := header.Peek(2); string(start) != "%!" {
		return nil
	}
	text, _ := io.ReadAll(header)
	values := map[string]string{}
	for _, m := range type1Entry.FindAllSubmatch(text, -1) {
		values[string(m[1])] = string(m[2]) + string(m[3])
	}
	f := &Font{Name: values["FullName"], Family: values["FamilyName"], Style: "normal", Stretch: "normal", Weight: 400}
	if f.Family == "" {
		return nil
	}
	if weight, found := type1Weights[strings.ToLower(values["Weight"])]; found {
		f.Weight = weight
	}
	if angle, _ := number.Parse(values["ItalicAngle"]); angle != 0 {
		f.Style = "italic"
	}
	if strings.Contains(strings.ToLower(f.Name), "oblique") {
		f.Style = "oblique"
	}
	return f
}

// type1Weights has the thickness for the words in Type 1 fonts.
var type1Weights = map[string]int{
	"thin": 100, "extralight": 200, "ultralight": 200, "light": 300, "book": 300, "regular": 400, "normal": 400, "roman": 400, "medium": 500,
	"demi": 600, "demibold": 600, "semibold": 600, "bold": 700, "extrabold": 800, "ultrabold": 800, "black": 900, "heavy": 900,
}

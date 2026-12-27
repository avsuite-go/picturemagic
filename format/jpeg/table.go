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

// Changed: ported to Go from coders/jpeg.c in ImageMagick 7.1.2-39.

package jpeg

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// errTable is the error for an incorrect file with quantization tables.
var errTable = errors.New("the file with the quantization tables is not correct")

// tableFile is a file in the format of quantization-table.xml of ImageMagick.
type tableFile struct {
	Tables []struct {
		Slot        string  `xml:"slot,attr"`
		Alias       string  `xml:"alias,attr"`
		Description *string `xml:"description"`
		Levels      *struct {
			Width   string `xml:"width,attr"`
			Height  string `xml:"height,attr"`
			Divisor string `xml:"divisor,attr"`
			Text    string `xml:",chardata"`
		} `xml:"levels"`
	} `xml:"table"`
}

// setTables reads the quantization tables from the file in the setting "jpeg:q-table".
func (e *encoder) setTables() error {
	path, found := e.o.Defines.Get("jpeg:q-table")
	if !found {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if e.tables, err = parseTables(file); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	e.numbers = make([]int, e.components())
	for i := range e.numbers {
		if i > 0 && e.color != codec.ColorGray && i < 3 {
			e.numbers[i] = 1
		}
		if e.tables[0] != nil {
			e.numbers[i] = 0
		}
		// A table is for its component and for all components after it.
		for n := 1; n <= i; n++ {
			if e.tables[n] != nil {
				e.numbers[i] = n
			}
		}
	}
	return nil
}

// parseTables returns the tables for the slots from 0 to 3. The value nil is for a slot without a table.
//
// Parameters:
//   - r: the XML text.
func parseTables(r io.Reader) (tables [4]*codec.QuantTable, err error) {
	var file tableFile
	decoder := xml.NewDecoder(r)
	// The usual file gives the character set Latin 1, but the numbers are the same in all sets.
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := decoder.Decode(&file); err != nil {
		return tables, fmt.Errorf("%w: %v", errTable, err)
	}
	for slot := range tables {
		for _, t := range file.Tables {
			if name := strconv.Itoa(slot); t.Slot != name && t.Alias != name {
				continue
			}
			if t.Levels == nil || t.Description == nil {
				return tables, errTable
			}
			width, _ := number.Parse(t.Levels.Width)
			height, _ := number.Parse(t.Levels.Height)
			divisor, _ := number.Parse(t.Levels.Divisor)
			if tables[slot], err = parseLevels(t.Levels.Text, int(width)*int(height), divisor); err != nil {
				return tables, err
			}
			break
		}
	}
	return tables, nil
}

// parseLevels reads the numbers of a table. If there are less than 64 numbers, the last number continues.
//
// Parameters:
//   - text: the numbers with commas between them.
//   - count: the number of numbers.
//   - divisor: the divisor for all numbers.
func parseLevels(text string, count int, divisor float64) (*codec.QuantTable, error) {
	fields := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) })
	if count < 1 || count > len(codec.QuantTable{}) || len(fields) != count || divisor == 0 {
		return nil, errTable
	}
	table := new(codec.QuantTable)
	for i := range table {
		v, n := number.Parse(fields[min(i, count-1)])
		if v = v/divisor + 0.5; n == 0 || !(v >= 1 && v < 1<<16) {
			return nil, errTable
		}
		table[i] = uint16(v)
	}
	return table, nil
}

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

package compound

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

// stream returns a stream with random contents.
//
// Parameters:
//   - name: its name.
//   - size: the number of bytes.
func stream(name string, size int) *Entry {
	data := make([]byte, size)
	r := rand.New(rand.NewPCG(uint64(size), 1))
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	if size == 0 {
		data = nil
	}
	return &Entry{Name: name, Stream: true, Data: data}
}

// write returns a file.
func write(t testing.TB, root *Entry) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := Write(&file, root); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// TestRoundTrip writes files with different sizes, and reads them again.
func TestRoundTrip(t *testing.T) {
	inside := &Entry{Name: "a directory", Class: [16]byte{1, 2, 3}}
	for i := range 40 {
		inside.Children = append(inside.Children, stream(fmt.Sprintf("s%02d", i), i*200))
	}
	for name, list := range map[string][]*Entry{
		"empty": nil, "no data": {stream("a", 0)}, "small": {stream("a", 1), stream("B", 64), stream("c", 4095)},
		"large": {stream("a", 4096), stream("b", 100000)}, "tree": {stream("long name", 10), inside},
		"list of the table": {stream("a", 110*128*512)}, "two lists": {stream("a", (109+127+1)*128*512)},
	} {
		root := &Entry{Name: "Root Entry", Class: [16]byte{9}, Children: list}
		got, err := Read(write(t, root))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if !reflect.DeepEqual(got, root) {
			t.Errorf("%s: the contents are different", name)
		}
	}
}

// TestFind examines paths.
func TestFind(t *testing.T) {
	root := &Entry{Children: []*Entry{{Name: "Store", Children: []*Entry{stream("data", 3)}}}}
	if e := root.Find("STORE", "Data"); e == nil || len(e.Data) != 3 {
		t.Errorf("the entry is %v", e)
	}
	if e := root.Find("store", "none"); e != nil {
		t.Errorf("the entry is %v", e)
	}
}

// TestDamaged reads files that are not correct.
func TestDamaged(t *testing.T) {
	file := write(t, &Entry{Children: []*Entry{stream("a", 100), stream("b", 10000)}})
	sectors := bytes.Clone(file)
	sectors[30] = 5
	for name, data := range map[string][]byte{"empty": nil, "text": make([]byte, 1000), "short": file[:3000], "sectors": sectors} {
		if _, err := Read(data); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
}

// FuzzRead makes sure that a damaged file cannot stop the program.
func FuzzRead(f *testing.F) {
	f.Add(write(f, &Entry{Children: []*Entry{stream("a", 100), stream("b", 5000), {Name: "c", Children: []*Entry{stream("d", 70)}}}}))
	f.Fuzz(func(t *testing.T, data []byte) { Read(data) })
}

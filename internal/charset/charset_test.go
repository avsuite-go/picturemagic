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

package charset

import "testing"

// TestTables makes sure that each table has a character for each byte.
func TestTables(t *testing.T) {
	for name, table := range tables {
		if len(table) != 128 {
			t.Errorf("%s has %d characters", name, len(table))
		}
	}
	if len(Symbols) != 0xff-0x20 {
		t.Errorf("the font Symbol has %d characters", len(Symbols))
	}
	if Symbols['a'-' '] != 'α' || Symbols['W'-' '] != 'Ω' || Symbols[0xa0-' '] != '€' || Symbols[0xe5-' '] != '∑' {
		t.Error("the positions in the font Symbol are not correct")
	}
}

// TestDecode reads one text in different character sets.
func TestDecode(t *testing.T) {
	for name, want := range map[string]string{"cp1252": "aÀ€", "windows-1251": "aАЂ", "Windows-1253": "aΐ€", "": "aÀ\u0080"} {
		if got := string(Decode([]byte{'a', 0xc0, 0x80}, name)); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
		if Known(name) != (name != "") {
			t.Errorf("%s: the result of Known is not correct", name)
		}
	}
}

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

package notation

import (
	"encoding/json"
	"testing"
)

// sample returns a group with each type of value.
func sample() *Group {
	inner := (&Group{}).Add("a b", Text("1: \"x\"\n\x01")).Add("empty", Text("")).AddTo(Word("n[1,2]"), Texts{"a", "b,c"})
	inner.Loose = true
	return (&Group{}).Add("image", (&Group{}).
		Add("inner", inner).
		Add("nan", Plain("-nan")).
		Add("words", Words{"x", "y"}).
		Add("numbers", Numbers{"1", "inf"}).
		Add("colors", Colors{"#1", "#2", "#3", "#4", "#5", "#6"}))
}

// TestNotations compares the texts with the layout of ImageMagick.
func TestNotations(t *testing.T) {
	wantJSON := `[{
  "image": {
    "inner": {
      "a b": "1: \"x\"\n\u0001",
      "empty": null,
      "n[1,2]": ["a","b,c"]
    },
    "nan": null,
    "words": [ "x", "y"],
    "numbers": [1, null],
    "colors": [
      "#1","#2","#3","#4","#5",
      "#6"
    ]
  }
}]`
	got := JSON([]*Group{sample()})
	if got != wantJSON {
		t.Errorf("JSON is\n%s\nand not\n%s", got, wantJSON)
	}
	if !json.Valid([]byte(got)) {
		t.Error("the text is not correct JSON")
	}
	wantYAML := "---\n  image: \n    inner: \n      a b: \"1: \\\"x\\\"\\n\\u0001\"\n      empty: null\n      n[1,2]: [a, \"b,c\"]\n     \n" +
		"    nan: -nan\n    words: [x, y]\n    numbers: [1, inf]\n    colors: \n" +
		"      - '#1'\n      - '#2'\n      - '#3'\n      - '#4'\n      - '#5'\n      - '#6'\n      \n    \n...\n"
	if got := YAML([]*Group{sample()}); got != wantYAML {
		t.Errorf("YAML is\n%q\nand not\n%q", got, wantYAML)
	}
}

// FuzzText makes sure that each text gives correct JSON, and that an incorrect character does not stop the program.
func FuzzText(f *testing.F) {
	for _, text := range []string{"", "a", "\xff\"\\", "é\x00\x1f", "- a", " "} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if v := Text(text).json(0); !json.Valid([]byte(v)) {
			t.Errorf("%q gives %s", text, v)
		}
		Text(text).yaml(0)
	})
}

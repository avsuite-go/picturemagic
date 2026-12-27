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

package token

import (
	"slices"
	"testing"
)

// TestNext divides texts into tokens.
func TestNext(t *testing.T) {
	for text, want := range map[string][]string{
		"":                             nil,
		"fill red":                     {"fill", "red"},
		"circle 1,-2.5e1 50%":          {"circle", "1", ",", "-2.5e1", "50%"},
		`text 'a b' "c\"d" {e f} "g`:   {"text", "a b", `c"d`, "e f", "g"},
		"fill rgb(1, 2, 3) url(#name)": {"fill", "rgb(1, 2, 3)", "name"},
		"a=b; NanumGothic #fff":        {"a", "=", "b", ";", "NanumGothic", "#fff"},
		"x</y></z":                     {"x", "</y>", "</z"},
	} {
		var got []string
		for r := (Reader{Rest: text}); r.Rest != ""; {
			got = append(got, r.Next())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// TestNumber reads numbers with different separators.
func TestNumber(t *testing.T) {
	r := Reader{Rest: "1 ,2,3 x"}
	for want := 1.0; want < 4; want++ {
		if v, ok := r.Number(); !ok || v != want {
			t.Errorf("%v: %v %v", want, v, ok)
		}
	}
	if _, ok := r.Number(); ok || r.IsNumber() {
		t.Error("a word is a number")
	}
}

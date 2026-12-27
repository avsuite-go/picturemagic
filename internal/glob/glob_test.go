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

package glob

import (
	"strings"
	"testing"
	"time"
)

// TestMatch examines the patterns for names.
func TestMatch(t *testing.T) {
	for _, test := range []struct {
		name, pattern string
		want          bool
	}{
		{"a.png", "*.png", true}, {"a.png", "?.p[m-o]g", true}, {"a.png", "?.p[a-c]g", false}, {"a.png", "*.{gif,png}", true},
		{"a*", `a\*`, true}, {"ab", `a\*`, false}, {"", "*", true}, {"a", "", false}, {"abcabd", "*abd", true}, {"a", "[", false},
		{"a", "{a", false}, {"a,b", `{x,a\,b}`, true}, {"é.png", "?.png", true}, {"]", `[\]]`, true}, {"-", "[a-]", true},
		{"/home/a/.ssh/key", "*/.{aws,ssh}/*", true}, {"/home/a/ssh/key", "*/.{aws,ssh}/*", false}, {"FD:3", "[Ff][Dd]:*", true},
		{"ab", "a{b*,c}", true}, {"ab", "*{,c}", true}, {"abc", "*{b,c}*{c,d}", true},
	} {
		if got := Match(test.name, test.pattern); got != test.want {
			t.Errorf("%q with %q gives %v", test.name, test.pattern, got)
		}
	}
	if !Fold("PNG:a", "png:*") {
		t.Error("the case of the letters has an effect")
	}
}

// TestTime makes sure that a pattern with many special characters does not need a long time.
func TestTime(t *testing.T) {
	start := time.Now()
	Match(strings.Repeat("a", 5000), strings.Repeat("a*", 200)+"b")
	Match(strings.Repeat("a", 5000), strings.Repeat("*?", 200)+"b")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the time is %v", d)
	}
}

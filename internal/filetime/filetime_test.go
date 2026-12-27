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

package filetime

import (
	"testing"
	"time"
)

// TestNow makes sure that the variable selects the time, and that a wrong value has no effect.
func TestNow(t *testing.T) {
	t.Setenv(Variable, "1234567890")
	if got := Now().Format(time.RFC3339); got != "2009-02-13T23:31:30Z" {
		t.Errorf("the time is %s", got)
	}
	for _, text := range []string{"", "0", "-5", "today"} {
		t.Setenv(Variable, text)
		if age := time.Since(Now()); age < 0 || age > time.Minute {
			t.Errorf("%q: the time is %s ago", text, age)
		}
	}
}

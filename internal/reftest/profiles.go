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

package reftest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// profileDirectory returns the directory with the color profiles of the tests of the module lcms. The module cache has it.
var profileDirectory = sync.OnceValue(func() string {
	path, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/avsuite-go/imagelibs/lcms").Output()
	if err != nil {
		panic(fmt.Sprintf("the directory of the module lcms: %v", err))
	}
	return filepath.Join(strings.TrimSpace(string(path)), "testdata")
})

// Profile returns a color profile. It does not need the C program.
//
// Parameters:
//   - name: the path of the profile without its extension, such as "test1" for a printer with four inks, "test5" for a screen, or
//     "virtual/sRGB".
func Profile(name string) []byte {
	data, err := os.ReadFile(filepath.Join(profileDirectory(), name+".icc"))
	if err != nil {
		panic(err)
	}
	return data
}

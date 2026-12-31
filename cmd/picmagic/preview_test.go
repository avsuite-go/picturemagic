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

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/testfonts"
)

// polaroids are command lines for the option "-polaroid", one in each line.
const polaroids = `
noise.ppm -polaroid 5 out.pam
noise.ppm -polaroid -10 out.miff
noise.ppm -font truetype.ttf -caption %wx%h -polaroid 0 out.pam
noise.ppm -resize 500% -font truetype.ttf -caption Several_words -gravity east -fill red -bordercolor yellow -background blue -polaroid 8 out.pam
noise.ppm -seed 7 +polaroid out.pam`

// init adds the command lines for [polaroids] and one for the shear of samples that are not between black and white to the
// comparison with the C program.
func init() {
	for line := range strings.Lines(strings.TrimSpace(polaroids)) {
		lines = append(lines, strings.Fields(line))
	}
	lines = append(lines, strings.Fields("noise.ppm -resize 300% -shear 5x8 out.pam"))
}

// runPreview makes a preview as a PPM file.
//
// Parameters:
//   - name: the name of the operation.
func runPreview(t *testing.T, name string) []byte {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(previewLine(name), strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("the result for %s is %d: %s", name, code, &stderr)
	}
	return stdout.Bytes()
}

// previewLine returns the command line for a preview.
//
// Parameters:
//   - name: the name of the operation.
func previewLine(name string) []string {
	return []string{"-seed", "5", "-font", testfonts.TrueType, "-size", "20x15", "gradient:red-blue", "-preview", name, "-depth", "8", "ppm:-"}
}

// TestPreviews makes a preview for each operation. All have the same size, but not the same pixels.
func TestPreviews(t *testing.T) {
	t.Chdir(testfonts.Directory(t))
	seen := map[string]string{}
	for _, name := range command.Names("preview") {
		data := string(runPreview(t, name))
		if other := seen[data]; other != "" {
			t.Errorf("the previews %s and %s are the same", name, other)
		}
		seen[data] = name
	}
	if len(seen) != 29 {
		t.Errorf("the number of the previews is %d", len(seen))
	}
}

// TestPreviewReference compares previews with the C program. The label in the middle is different, because ImageMagick does not
// replace the escapes there.
func TestPreviewReference(t *testing.T) {
	program := reftest.Find(t)
	directory := testfonts.Directory(t)
	t.Chdir(directory)
	fonts := fmt.Sprintf(`<typemap><type name="Test" family="helvetica" weight="400" style="normal" stretch="normal" format="ttf" glyphs="%s"/></typemap>`,
		filepath.Join(directory, testfonts.TrueType))
	if err := os.WriteFile("type.xml", []byte(fonts), 0o600); err != nil {
		t.Fatal(err)
	}
	program = program.With("MAGICK_CONFIGURE_PATH=" + directory)
	for _, name := range strings.Fields("AddNoise Blur Despeckle Dull Grayscale Hue Quantize Raise Roll Rotate Spiff Swirl Threshold Wave") {
		want, got := program.Run(t, nil, previewLine(name)...), runPreview(t, name)
		if len(got) != len(want) {
			t.Fatalf("%s: the files have %d and %d bytes", name, len(got), len(want))
		}
		var width, height int
		if _, err := fmt.Sscanf(string(got), "P6\n%d %d\n", &width, &height); err != nil {
			t.Fatal(err)
		}
		different, first := [][2]int(nil), len(got)-3*width*height
		for i := range width * height {
			x, y := i%width, i/width
			inLabel := x > width/3 && x < 2*width/3 && y > height/2 && y < 2*height/3
			if at := first + 3*i; !inLabel && !bytes.Equal(got[at:at+3], want[at:at+3]) {
				different = append(different, [2]int{x, y})
			}
		}
		if len(different) > 0 {
			t.Errorf("%s: %d pixels are different, first at %d", name, len(different), different[0])
		}
	}
}

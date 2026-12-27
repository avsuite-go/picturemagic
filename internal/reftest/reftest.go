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

// Package reftest compares the port with the C program of ImageMagick.
//
// The environment variable MAGICK_REFERENCE gives the path to the program. If the variable is not set, the comparisons are
// skipped. If the variable is set but the program does not operate, the tests fail. Thus CI cannot skip a comparison by accident.
package reftest

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/raster"
)

// Variable is the name of the environment variable with the path to the C program.
const Variable = "MAGICK_REFERENCE"

// Version is the version of the C program that the port follows.
const Version = "7.1.2-39"

// Program is the C program of ImageMagick.
type Program struct {
	path        string
	environment []string
	files       bool     // The program reads and writes files, and not the standard input and output.
	records     *records // The results of earlier runs, or nil if the program always operates.
}

// WithFiles returns the program with a different way for the input and the output: files, and not the standard input and output. The
// program does not know its position in the standard input and output, and thus some of its readers refuse each image that comes from
// there, and some of its writers make files that are not correct.
func (p Program) WithFiles() Program {
	p.files = true
	return p
}

// outputName is the name of the file that the program writes. Some writers use it in the file.
const outputName = "output"

// OutputName returns the name of the file that the program writes, or "" if it writes to the standard output.
func (p Program) OutputName() string {
	if p.files {
		return outputName
	}
	return ""
}

// useFiles writes the input to a file, and returns the arguments with the names of files. The first and the last argument that end with
// ":-" change.
//
// Parameters:
//   - directory: the directory for the files.
//   - input: the input.
//   - args: the arguments. They do not change.
func useFiles(directory string, input []byte, args []string) (output string, changed []string, err error) {
	changed = slices.Clone(args)
	const name = "input"
	if i := slices.IndexFunc(args, isStandard); i >= 0 {
		changed[i] = strings.TrimSuffix(args[i], "-") + name
	}
	if last := len(args) - 1; isStandard(changed[last]) {
		output = filepath.Join(directory, outputName)
		changed[last] = strings.TrimSuffix(args[last], "-") + outputName
	}
	return output, changed, os.WriteFile(filepath.Join(directory, name), input, 0o600)
}

// isStandard tells if an argument is the standard input or output with the name of a format.
func isStandard(argument string) bool { return strings.HasSuffix(argument, ":-") }

// With returns the program with more environment variables, such as "NAME=VALUE".
func (p Program) With(environment ...string) Program {
	p.environment = slices.Concat(p.environment, environment)
	return p
}

// clearMemory is the environment variable that makes the C library fill new memory with zeros. Some images of the C program have
// pixels without a value, such as those of "-subimage" outside the search area. Without the variable, these pixels are random.
const clearMemory = "MALLOC_PERTURB_=255"

// Find returns the C program, or skips the test.
func Find(t testing.TB) Program {
	t.Helper()
	path := os.Getenv(Variable)
	if path == "" {
		t.Skip(Variable + " is not set")
	}
	p := Program{path: path}.With(clearMemory)
	p.requireVersion(t)
	return p
}

// requireVersion stops the test if the program does not have the correct version and the correct type of samples.
func (p Program) requireVersion(t testing.TB) {
	t.Helper()
	if version := string(p.Run(t, nil, "-version")); !strings.Contains(version, "ImageMagick "+Version+" Q16-HDRI") {
		t.Fatalf("%s is not ImageMagick %s Q16-HDRI: %s", p.path, Version, version)
	}
}

// Try runs the program and returns its output and its error.
//
// Parameters:
//   - input: the standard input.
//   - args: the arguments.
func (p Program) Try(input []byte, args ...string) ([]byte, error) {
	if r := p.records; r != nil {
		p.records = nil
		return r.try(input, args, func() ([]byte, error) { return p.Try(input, args...) })
	}
	if !p.files || len(input) == 0 {
		return p.command(input, args).Output()
	}
	directory, err := os.MkdirTemp("", "picturemagic-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	output, args, err := useFiles(directory, input, args)
	if err != nil {
		return nil, err
	}
	cmd := p.command(nil, args)
	cmd.Dir = directory // The names of the files in the arguments, and thus also in the output, are without a directory.
	standard, err := cmd.Output()
	if err != nil || output == "" {
		return standard, err
	}
	return os.ReadFile(output)
}

// Messages runs the program and returns the text from stderr and its error.
//
// Parameters:
//   - args: the arguments.
func (p Program) Messages(args ...string) (string, error) {
	cmd := p.command(nil, args)
	var text strings.Builder
	cmd.Stderr = &text
	err := cmd.Run()
	return text.String(), err
}

// command prepares the program.
//
// Parameters:
//   - input: the standard input.
//   - args: the arguments.
func (p Program) command(input []byte, args []string) *exec.Cmd {
	cmd := exec.Command(p.path, args...)
	// The configuration of the computer must not change the result.
	cmd.Env = append([]string{"HOME=/nonexistent", "LC_ALL=C"}, p.environment...)
	if seconds := os.Getenv(filetime.Variable); seconds != "" {
		cmd.Env = append(cmd.Env, filetime.Variable+"="+seconds) // The two programs must write the same time.
	}
	cmd.Stdin = bytes.NewReader(input)
	return cmd
}

// Run runs the program and returns its output. The test stops if there is an error.
//
// Parameters:
//   - input: the standard input.
//   - args: the arguments.
func (p Program) Run(t testing.TB, input []byte, args ...string) []byte {
	t.Helper()
	output, err := p.Try(input, args...)
	if err != nil {
		text := ""
		if e, ok := err.(*exec.ExitError); ok {
			text = string(e.Stderr)
		}
		t.Fatalf("magick %q: %v\n%s", args, err, text)
	}
	return output
}

// Image has the results of the C program for one image.
type Image struct {
	Width, Height int
	Depth         int
	Space         string
	Alpha         bool
	Comment       string
	Details       string    // The orientation, the page, the resolution and the time information.
	Pix           []float32 // Red, green, blue, black and alpha for each pixel, with the same range as in the port.
}

// Read lets the C program read a file.
//
// Parameters:
//   - file: the file.
//   - format: the name of its format.
//   - settings: the options before the name of the file, such as "-size" and "10x20".
func (p Program) Read(t testing.TB, file []byte, format string, settings ...string) []Image {
	t.Helper()
	return p.read(t, file, format+":-", settings)
}

// ReadFile lets the C program read a file on the disk.
//
// Parameters:
//   - name: the format and the name of the file.
//   - settings: the options before the name of the file.
func (p Program) ReadFile(t testing.TB, name string, settings ...string) []Image {
	t.Helper()
	return p.read(t, nil, name, settings)
}

// read lets the C program read a file.
//
// Parameters:
//   - input: the standard input.
//   - name: the format and the name of the file.
//   - settings: the options before the name of the file.
func (p Program) read(t testing.TB, input []byte, name string, settings []string) []Image {
	t.Helper()
	run := func(args ...string) []byte {
		return p.Run(t, input, slices.Concat(settings, []string{name}, args)...)
	}
	images := parseDetails(t, run("-format", detailsFormat, "info:-"))
	comments := strings.Split(string(run("-format", "%[comment]\x1e", "info:-")), "\x1e")
	raw := []byte(nil)
	if len(images) > 0 {
		var args []string
		if slices.ContainsFunc(images, func(m Image) bool { return !m.printable() }) {
			args = []string{"-set", "colorspace", "sRGB"}
		}
		// The interlace method for the input must not change the order of these samples.
		args = append(append(args, "-interlace", "none"), exact...)
		raw = run(append(args, images[0].channels()+":-")...)
	}
	for index := range images {
		m := &images[index]
		m.Comment = comments[index]
		m.Pix, raw = unpack(t, raw, *m)
	}
	if len(raw) != 0 {
		t.Fatalf("the C program gives %d more bytes", len(raw))
	}
	return images
}

// detailsFormat lets the C program write the details of an image. The program cannot write the properties of several images as one
// JSON text, thus each line is one image.
const detailsFormat = `[%w,%h,%z,"%[colorspace]","%A","%[orientation] %Wx%H%X%Y %xx%y %U %T %D"]` + "\n"

// parseDetails reads the lines that the C program writes with [detailsFormat].
func parseDetails(t testing.TB, text []byte) []Image {
	t.Helper()
	var images []Image
	for decoder := json.NewDecoder(bytes.NewReader(text)); decoder.More(); {
		var m Image
		var alpha string
		if err := decoder.Decode(&[]any{&m.Width, &m.Height, &m.Depth, &m.Space, &alpha, &m.Details}); err != nil {
			t.Fatal(err)
		}
		m.Alpha = alpha != "Undefined" && alpha != "False"
		images = append(images, m)
	}
	return images
}

// exact has the arguments that let the C program write samples as numbers with 64 bits. They replace the settings for the input.
var exact = []string{"-define", "quantum:format=floating-point", "-depth", "64", "-endian", "LSB",
	"-define", "quantum:minimum=0", "-define", "quantum:maximum=1", "-define", "quantum:scale=65535"}

// channels returns the name of the format that has all samples of an image.
func (m *Image) channels() string {
	if m.Space == "CMYK" {
		return "CMYKA"
	}
	return "RGBA"
}

// printable tells if the C program can write the samples without a conversion.
func (m *Image) printable() bool {
	space, _ := raster.ParseColorspace(m.Space)
	return space.IsSRGBCompatible() || space == raster.CMYK
}

// unpack reads the samples of an image. It returns the samples and the bytes after them.
//
// Parameters:
//   - raw: the output of the C program with the arguments [exact].
//   - m: the image with its size and color space.
func unpack(t testing.TB, raw []byte, m Image) (pix []float32, rest []byte) {
	t.Helper()
	n := len(m.channels())
	size := 8 * n * m.Width * m.Height
	if len(raw) < size {
		t.Fatalf("the C program gives %d bytes for %d×%d pixels", len(raw), m.Width, m.Height)
	}
	raw, rest = raw[:size], raw[size:]
	pix = make([]float32, 0, 5*m.Width*m.Height)
	for ; len(raw) > 0; raw = raw[8*n:] {
		var v [5]float32
		for i := range n {
			v[i] = float32(math.Float64frombits(binary.LittleEndian.Uint64(raw[8*i:])) * raster.Max)
		}
		if n == 4 {
			v[3], v[4] = 0, v[3]
		}
		pix = append(pix, v[:]...)
	}
	return pix, rest
}

// Same reports the first difference between the images of the port and of the C program.
//
// Parameters:
//   - got: the images of the port.
//   - want: the images of the C program.
//   - tolerance: the permitted difference of a sample. The value 0 permits no difference.
func Same(t testing.TB, got []*raster.Image, want []Image, tolerance float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d images, the C program has %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		comment, _ := g.Properties.Get("comment")
		have := Image{g.Width(), g.Height(), g.Depth, g.Space.String(), g.Has(raster.Alpha), comment, details(g), nil}
		pix := w.Pix
		w.Pix = nil
		if a, b := toJSON(have), toJSON(w); a != b {
			t.Errorf("image %d: %s, the C program has %s", i, a, b)
			continue
		}
		w.Pix = pix
		SamePixels(t, g, w, tolerance)
	}
}

// SamePixels reports the samples that are different in an image of the port and of the C program.
//
// Parameters:
//   - got: the image of the port.
//   - want: the image of the C program.
//   - tolerance: the permitted difference, as a part of the sample or of the usual range, if that is larger. The value 0 permits no
//     difference.
func SamePixels(t testing.TB, got *raster.Image, want Image, tolerance float64) {
	t.Helper()
	if got.Width() != want.Width || got.Height() != want.Height {
		t.Errorf("%d×%d pixels, the C program has %d×%d", got.Width(), got.Height(), want.Width, want.Height)
		return
	}
	count, worst, first, all := 0, 0.0, -1, expand(got)
	for i, v := range all {
		w := want.Pix[i]
		if v == w {
			continue
		}
		d := math.Abs(float64(v)-float64(w)) / max(raster.Max, math.Abs(float64(w)))
		if d <= tolerance {
			continue
		}
		if count++; first < 0 || d > worst {
			worst, first = d, i
		}
	}
	if count > 0 {
		t.Errorf("%d of %d samples are different. The largest difference is in pixel (%d,%d), channel %d: %v, the C program has %v",
			count, len(all), first/5%got.Width(), first/5/got.Width(), first%5, all[first], want.Pix[first])
	}
}

// details returns the text for [Image.Details].
func details(m *raster.Image) string {
	page, resolution := m.Page, m.Resolution
	if page.Width == 0 || page.Height == 0 {
		page.Width, page.Height = m.Width(), m.Height()
	}
	return fmt.Sprintf("%v %dx%d%+d%+d %sx%s %v %d %v", m.Orientation, page.Width, page.Height, page.X, page.Y,
		density(resolution.X, resolution.Unit), density(resolution.Y, resolution.Unit), resolution.Unit, m.Animation.Delay, m.Animation.Dispose)
}

// density returns the text that the C program gives for one number of a resolution. If the file has none, it is 72 pixels per inch.
func density(v float64, unit raster.Unit) string {
	switch {
	case v != 0:
	case unit == raster.PixelsPerCentimeter:
		v = 72 / 2.54
	default:
		v = 72
	}
	return strconv.FormatFloat(v, 'g', 17, 64)
}

// toJSON returns a text with all fields.
func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// expand returns red, green, blue, black and alpha for each pixel.
func expand(m *raster.Image) []float32 {
	r, g, b := m.ColorOffsets()
	k, a, n := m.Offset(raster.Black), m.Offset(raster.Alpha), len(m.Channels())
	out := make([]float32, 0, 5*m.Width()*m.Height())
	for p := m.Pix; len(p) >= n; p = p[n:] {
		v := [5]float32{p[r], p[g], p[b], 0, raster.Max}
		if k >= 0 {
			v[3] = p[k]
		}
		if a >= 0 {
			v[4] = p[a]
		}
		out = append(out, v[:]...)
	}
	return out
}

// input returns the samples of an image, and the arguments that let the C program read them. The samples have 64 bits.
func input(m *raster.Image) (raw []byte, args []string) {
	channels, all := "RGB", expand(m)
	if m.Space == raster.CMYK {
		channels = "CMYK"
	}
	if m.Has(raster.Alpha) {
		channels += "A"
	}
	raw = make([]byte, 0, 8*len(all))
	for i, v := range all {
		if i%5 < 3 || i%5 == 3 && m.Space == raster.CMYK || i%5 == 4 && m.Has(raster.Alpha) {
			raw = binary.LittleEndian.AppendUint64(raw, math.Float64bits(float64(v)/raster.Max))
		}
	}
	return raw, append(slices.Clone(exact), "-size", fmt.Sprintf("%dx%d", m.Width(), m.Height()), channels+":-",
		"-set", "colorspace", m.Space.String())
}

// Describe sends an image to the C program, and returns the text for a pattern with percent escapes.
//
// Parameters:
//   - m: the image.
//   - pattern: the pattern, such as "%w %[mean]".
func (p Program) Describe(t testing.TB, m *raster.Image, pattern string) string {
	t.Helper()
	raw, command := input(m)
	return string(p.Run(t, raw, append(command, "-precision", "15", "-format", pattern, "info:-")...))
}

// Convert sends an image to the C program, applies operations to it, and returns the result.
//
// Parameters:
//   - m: the image.
//   - args: the operations and settings, for example "-colorspace", "Lab".
func (p Program) Convert(t testing.TB, m *raster.Image, args ...string) Image {
	t.Helper()
	raw, command := input(m)
	command = append(command, args...)
	// The program would change the samples to SRGB when it writes them, thus the name of the space changes before that.
	const line = `{"Width":%w,"Height":%h,"Space":"%[colorspace]"}` + "\n"
	out := p.Run(t, raw, append(command, "-format", line, "-write", "info:-", "null:")...)
	var result Image
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !result.printable() {
		command = append(command, "-set", "colorspace", "sRGB")
	}
	result.Pix, _ = unpack(t, p.Run(t, raw, slices.Concat(command, exact, []string{result.channels() + ":-"})...), result)
	return result
}

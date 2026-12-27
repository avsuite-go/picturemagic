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

package command

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/canvas"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/raster"
)

// do runs a command line without standard input, and returns the standard output and the messages.
func do(t testing.TB, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, messages bytes.Buffer
	err = NewSession(strings.NewReader(""), &out, &messages).Run(args)
	return out.String(), messages.String(), err
}

// TestTables examines the tables from ImageMagick.
func TestTables(t *testing.T) {
	if o := FindOption("-RESIZE"); o == nil || o.Args != 1 || o.Flags != Each {
		t.Errorf("-resize is %v", o)
	}
	if o := FindOption("-foo"); o != nil {
		t.Errorf("-foo is %v", o)
	}
	for _, name := range Names("list") {
		var out bytes.Buffer
		if err := writeList(&out, name); err != nil && !errors.Is(err, format.ErrUnsupported) || err == nil && out.Len() == 0 {
			t.Errorf("the list %s gives %v", name, err)
		}
	}
	for name, s := range pure {
		if special := s.check == anyText || s.check == numbers || s.check == color || s.check == toggle; !special && Names(s.check) == nil {
			t.Errorf("%s: there is no list %s", name, s.check)
		}
	}
}

// TestMatchName examines the rules for names.
func TestMatchName(t *testing.T) {
	for _, test := range []struct{ list, text, want string }{
		{"gravity", "north_west", "NorthWest"}, {"gravity", "NORTH-west", "NorthWest"}, {"Compress", "RunlengthEncoded", "RLE"},
		{"gravity", "zz", ""}, {"gravity", "", ""}, {"zork", "a", ""}, {"gravity", "north,east", "North"},
	} {
		if got, known := MatchName(test.list, test.text); got != test.want || known != (test.want != "") {
			t.Errorf("%s in %s is %q", test.text, test.list, got)
		}
	}
}

// TestMatch examines the patterns for names.
func TestMatch(t *testing.T) {
	for _, test := range []struct {
		name, pattern string
		want          bool
	}{
		{"a.png", "*.png", true}, {"a.png", "?.p[m-o]g", true}, {"a.png", "?.p[^n]g", false}, {"a.png", "*.{gif,png}", true},
		{"a*", `a\*`, true}, {"ab", `a\*`, false}, {"", "*", true}, {"a", "", false}, {"abcabd", "*abd", true}, {"a", "[", false},
	} {
		if got := match(test.name, test.pattern, false); got != test.want {
			t.Errorf("%q with %q gives %v", test.name, test.pattern, got)
		}
	}
	if !match("PNG:a", "png:*", true) {
		t.Error("the case of the letters has an effect")
	}
}

// TestSplitName examines the parts of file arguments.
func TestSplitName(t *testing.T) {
	for text, want := range map[string]fileName{
		"a.png": {"", "a.png", ""}, "png:a[0]": {"PNG", "a", "0"}, "a[1-3,5]": {"", "a", "1-3,5"}, "a[50x50+1+2]": {"", "a", "50x50+1+2"},
		"a[b]": {"", "a[b]", ""}, ":a": {"", ":a", ""}, "%[a:b].png": {"", "%[a:b].png", ""}, "xc:rgb(1,2,3)": {"XC", "rgb(1,2,3)", ""},
	} {
		if got := splitName(text); got != want {
			t.Errorf("%q gives %+v", text, got)
		}
	}
	for path, want := range map[string]string{"a.svg.gz": "svg", "a.gz": "gz", "a/.b": "", "a.b/c": "", "x.y.PNG": "PNG"} {
		if got := formatName(path); got != want {
			t.Errorf("the extension of %q is %q", path, got)
		}
	}
}

// TestScenes examines lists of scenes.
func TestScenes(t *testing.T) {
	for _, test := range []struct {
		text string
		step int
		want []int
	}{
		{"0", 1, []int{0}}, {"-1", 1, []int{3}}, {"1-3", 1, []int{1, 2, 3}}, {"3-0", 2, []int{3, 1}}, {"0,-2 1", 1, []int{0, 2, 1}},
		{"0--1", 1, []int{0, 1, 2, 3}}, {"4", 1, nil}, {"-9", 1, nil}, {"0-3", 3, []int{0, 3}},
	} {
		if got, err := selectScenes(test.text, 4, test.step); !slices.Equal(got, test.want) || (err != nil) != (test.want == nil) {
			t.Errorf("%q gives %v, %v", test.text, got, err)
		}
	}
}

// TestRegister examines errors in the use of [Register].
func TestRegister(t *testing.T) {
	for _, name := range []string{"zork", "fuzz"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s gives no panic", name)
				}
			}()
			Register(name, Handler{Set: func(*Call) error { return nil }})
		}()
	}
}

// TestErrors examines command lines that are not correct.
func TestErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	for args, want := range map[string]string{
		"xc:red ( null:":                  "unbalanced parenthesis",
		"xc:red ) null:":                  "unbalanced parenthesis",
		"xc:red { null:":                  "unbalanced braces",
		"xc:red } null:":                  "unbalanced curly braces",
		"xc:red -foo null:":               "unrecognized option '-foo'",
		"xc:red -resize null:":            "missing required argument '-resize'",
		"xc:red -gravity zz null:":        "unrecognized gravity type '-gravity' 'zz'",
		"xc:red -fuzz zz null:":           "invalid argument for option '-fuzz' 'zz'",
		"-repage 5x5 null:":               "no images found for operation '-repage'",
		"xc:red -swap 0,1 null:":          "invalid image index",
		"xc:red -insert 4 null:":          "no such image",
		"xc:red -clone 7 null:":           "invalid image index '7'",
		"xc:red -quality":                 "missing output filename",
		"no.ppm null:":                    "unable to open image 'no.ppm'",
		"xc:red -list zork null:":         "unrecognized list type",
		"xc:red +define zork null:":       "no such option",
		"xc:red -write no/a.ppm null:":    "unable to open image 'no/a.ppm'",
		"xc:red -affinity a.ppm null:":    "option deprecated",
		"-size 9999999x9999999 xc: null:": "limit",
	} {
		if _, _, err := do(t, strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: the error is %v", args, err)
		}
	}
	if err := NewSession(nil, nil, nil).Run(nil); err == nil {
		t.Error("an empty command line gives no error")
	}
	_, _, err := do(t, "xc:red", "-foo", "null:")
	if _, fatal := errors.AsType[FatalError](err); !fatal {
		t.Error("the error is not fatal")
	}
}

// TestCopies makes sure that a change of a copy does not change the original.
func TestCopies(t *testing.T) {
	out, _, err := do(t, "xc:red", "-set", "comment", "a", "(", "+clone", "-set", "comment", "b", "-repage", "9x9", ")", "-format", "%c %g|", "info:")
	if want := "a 1x1+0+0|b 9x9+0+0|"; err != nil || out != want {
		t.Errorf("the output is %q, %v", out, err)
	}
}

// TestWarnings examines the option -quiet.
func TestWarnings(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		args := []string{"xc:red", "-format", "%[foo]", "info:"}
		if quiet {
			args = append([]string{"-quiet"}, args...)
		}
		if _, messages, err := do(t, args...); err != nil || (messages == "") != quiet {
			t.Errorf("the messages are %q, %v", messages, err)
		}
	}
}

// TestInfoFormat writes the information without a session.
func TestInfoFormat(t *testing.T) {
	m, err := raster.New(3, 2, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := format.Encode(&out, []*raster.Image{m}, "info", nil); err != nil || !strings.Contains(out.String(), "3x2 16-bit sRGB") {
		t.Errorf("the output is %q, %v", out.String(), err)
	}
}

// TestBrokenFile makes sure that a failed operation does not leave a file.
func TestBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if _, _, err := do(t, "xc:red", "-format", "%[w", "info:"+path); err == nil {
		t.Error("there is no error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is there")
	}
}

// FuzzExpand makes sure that no text stops the program.
func FuzzExpand(f *testing.F) {
	for _, text := range []string{"%w %[x] \\n &lt;", "%[option:*]", "%[", "%", "\\", "%[a[b]c]", "5%w"} {
		f.Add(text)
	}
	m, err := raster.New(2, 2, raster.SRGB, raster.Alpha)
	if err != nil {
		f.Fatal(err)
	}
	s := NewSession(nil, nil, &bytes.Buffer{})
	s.quiet = true
	s.Images = []*Picture{{Image: m}}
	f.Fuzz(func(t *testing.T, text string) {
		if strings.HasPrefix(strings.TrimSpace(text), "@") {
			return // The text is the name of a file.
		}
		s.Expand(s.Images[0], text)
		s.fillName(s.Images[0], text, 5)
		splitName(text)
		selectScenes(text, 4, 1)
	})
}

// TestInform examines the parts of the information that no format of the comparison with the C program has.
func TestInform(t *testing.T) {
	m, err := raster.New(40, 30, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Pix {
		m.Pix[i] = float32(i)
	}
	m.Profiles.Set("icc", make([]byte, 128))
	m.Profiles.Set("iptc", []byte("x\x1c\x02\x5a\x00\x03Ulm\x1c\x02\xc9\x00\x01a\x1c\x02\x01\xff\xffz"))
	m.Interlace, m.LittleEndian = raster.InterlaceLine, true
	var b strings.Builder
	p := &Picture{Image: m, File: "a.zork", Source: "b.zork", Format: "ZORK", Mode: 0o640, Bytes: 5e6}
	p.Artifacts.Set("identify:unique-colors", "true")
	if err := NewSession(nil, nil, nil).inform(&b, p, 1); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Base filename: b.zork", "Permissions: rw-r-----", "Format: ZORK\n", "Endianness: LSB", "Colors: 1200\n  Rendering",
		"Interlace: Line", "Profile-icc: 128 bytes\n    Profile-iptc: 21 bytes\n      City[2,90]: Ulm\n      Custom Field 2[2,201]: a\n      unknown[2,1]: z\n",
		"Artifacts:\n    identify:unique-colors: true", "Filesize: 4.76837MiB", "Number pixels: 1200\n"} {
		if !strings.Contains(b.String(), "  "+line) {
			t.Errorf("the text %q is not in\n%s", line, &b)
		}
	}
}

// BenchmarkExpand measures a usual text for the option -format.
func BenchmarkExpand(b *testing.B) {
	m, err := raster.New(2, 2, raster.SRGB)
	if err != nil {
		b.Fatal(err)
	}
	s := NewSession(nil, nil, nil)
	s.Images = []*Picture{{Image: m}}
	for b.Loop() {
		s.Expand(s.Images[0], `%f: %wx%h %[colorspace] %z-bit %m\n`)
	}
}

// BenchmarkRun measures the options without the work on samples.
func BenchmarkRun(b *testing.B) {
	args := strings.Fields("xc:red -gravity center -fuzz 5% ( +clone -set comment a ) -background blue -delete 0 null:")
	for b.Loop() {
		do(b, args...)
	}
}

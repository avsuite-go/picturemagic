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

package msl_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/command"
	_ "github.com/avsuite-go/picturemagic/command/msl"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/all"
)

// convert does a command line of a tool, and returns the text of stdout.
func convert(t *testing.T, stdin string, tool string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := command.NewSession(strings.NewReader(stdin), &stdout, &stderr)
	if err := command.FindTool(tool).Run(s, args); err != nil {
		t.Fatalf("%s %q: %v\n%s", tool, args, err, &stderr)
	}
	return stdout.String()
}

// TestElements compares elements with options of the command line. The C program does not do these elements, because an error in its code
// makes all elements with the first letter "s" unknown. It also does nothing for <trim>.
func TestElements(t *testing.T) {
	for script, line := range map[string]string{
		`<sample geometry="50%"/>`:                         "-sample 50%",
		`<sample width="9" height="4"/>`:                   "-sample 9x4!",
		`<scale geometry="150%"/>`:                         "-scale 150%",
		`<segment/>`:                                       "-segment 1x1.5",
		`<segment geometry="2"/>`:                          "-segment 2x1.5",
		`<set colorspace="gray"/>`:                         "-colorspace gray",
		`<set opacity="50%"/>`:                             "-alpha set -channel A -evaluate set 50% +channel",
		`<set gravity="south"/><crop geometry="4x3+1+1"/>`: "-gravity south -crop 4x3+1+1",
		`<shade azimuth="30" elevation="40" gray="true"/>`: "-shade 30x40",
		`<shade geometry="30x40" gray="true"/>`:            "-shade 30x40",
		`<shadow opacity="80" sigma="2" x="1" y="3"/>`:     "-shadow 80x2+1+3",
		`<sharpen/>`:                                       "-sharpen 0x1",
		`<sharpen radius="2" sigma="2"/>`:                  "-sharpen 2x2",
		`<shave geometry="2x1"/>`:                          "-shave 2x1",
		`<shear x="10" y="5" fill="red"/>`:                 "-background red -shear 10x5",
		`<solarize/>`:                                      "-solarize 50%",
		`<solarize threshold="20000"/>`:                    "-solarize 20000",
		`<strip/>`:                                         "-strip",
		`<swirl degrees="50"/>`:                            "-swirl 50",
		`<sync/>`:                                          "",
		`<read filename="xc:red"/><swap/>`:                 "xc:red +swap",
		`<read filename="xc:red"/><swap indexes="0,1"/>`:   "xc:red +swap",
		`<trim/>`:      "-trim",
		`<signature/>`: "",
	} {
		const source = "gradient:red-blue"
		got := convert(t, `<image size="16x12"><read filename="`+source+`"/>`+script+`<write filename="pam:-"/></image>`, "conjure", "msl:-")
		want := convert(t, "", "convert", append(append([]string{"-size", "16x12", source}, strings.Fields(line)...), "pam:-")...)
		if got != want {
			t.Errorf("%s: the result is not the same as that of %q", script, line)
		}
	}
}

// TestJoin examines the elements that join two images.
func TestJoin(t *testing.T) {
	const start = `<image id="a" size="4x4"><read filename="xc:lime"/><image><read filename="xc:red"/>`
	const end = `<write filename="pam:-"/></image></image>`
	// The first image has only red, and the image "a" has only green, thus the result is yellow.
	text := convert(t, start+`<stereo image="a"/>`+end, "conjure", "msl:-")
	if _, pixels, _ := strings.Cut(text, "ENDHDR\n"); !strings.HasPrefix(pixels, "\xff\xff\xff\xff\x00\x00") {
		t.Errorf("stereo: the result is %q", text)
	}
	if text := convert(t, start+`<stegano image="a"/>`+end, "conjure", "msl:-"); !strings.Contains(text, "WIDTH 4\nHEIGHT 4\n") {
		t.Errorf("stegano: the result is %q", text)
	}
}

// TestShade examines the light on an image that keeps its colors.
func TestShade(t *testing.T) {
	text := convert(t, `<image size="4x4"><read filename="xc:red"/><shade azimuth="30" elevation="90"/><write filename="pam:-"/></image>`,
		"conjure", "msl:-")
	if _, pixels, _ := strings.Cut(text, "ENDHDR\n"); !strings.HasPrefix(pixels, "\xff\xff\x00\x00\x00\x00") {
		t.Errorf("the result is %q", text)
	}
}

// TestSet examines the properties from the element <set>, and the options of the program.
func TestSet(t *testing.T) {
	const script = `<image size="4x3"><read filename="xc:red"/><set Title="%[word]" density="30x40" page="9x9+1+1"/>
		<read filename="xc:red"/><write filename="info:-"/></image>`
	text := convert(t, script, "conjure", "-word", "two words", "-format", "%[title] %x %g|", "msl:-")
	if want := "two words 30 4x3+0+0| 30 9x9+1+1|"; text != want {
		t.Errorf("the result is %q, not %q", text, want)
	}
}

// TestProblems examines scripts that have an error only in the port.
func TestProblems(t *testing.T) {
	const read = `<image size="4x4"><read filename="xc:red"/>`
	for script, want := range map[string]string{
		read + `<annotate text="A"/></image>`:                 "annotate",
		read + `<composite image="nobody"/></image>`:          "no image 'nobody'",
		read + `<map/></image>`:                               "missing an image",
		read + `<border fill="nocolor"/></image>`:             "nocolor",
		`<image><read filename="msl:other"/></image>`:         "script in a script",
		`<read filename="xc:red"/>`:                           "must be in an element 'image'",
		strings.Repeat("<msl>", 601):                          "nested too deeply",
		`<!DOCTYPE a [<!ENTITY b "c">]><print output="&b;"/>`: "entity",
	} {
		var stderr strings.Builder
		s := command.NewSession(strings.NewReader(script), io.Discard, &stderr)
		if err := command.FindTool("conjure").Run(s, []string{"msl:-"}); err == nil || !strings.Contains(stderr.String(), want) {
			t.Errorf("%.80s: the error is %v, with the message %q", script, err, &stderr)
		}
	}
}

// TestReader examines a script as an image for the command line. A file cannot contain a script.
func TestReader(t *testing.T) {
	const script = `<image size="4x4"><read filename="xc:red"/><write filename="info:-"/></image>`
	if text := convert(t, script, "convert", "msl:-", "-format", "%m %w %h", "info:-"); !strings.Contains(text, " 4x4 ") || !strings.HasSuffix(text, "MSL 1 1") {
		t.Errorf("the result is %q", text)
	}
	var stderr strings.Builder
	s := command.NewSession(strings.NewReader(script), io.Discard, &stderr)
	if err := command.FindTool("convert").Run(s, []string{"-size", "9x9", "tile:msl:-", "info:-"}); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error is %v, with the message %q", err, &stderr)
	}
	if err := command.FindTool("convert").Run(s, []string{"xc:red", "msl:-"}); err == nil {
		t.Error("the program writes a script")
	}
}

// BenchmarkScript measures the time that a script needs without its operations on images.
func BenchmarkScript(b *testing.B) {
	script := `<image size="1x1"><read filename="xc:red"/>` + strings.Repeat(`<get width="wide"/><negate/>`, 100) + `</image>`
	for b.Loop() {
		s := command.NewSession(strings.NewReader(script), io.Discard, io.Discard)
		if err := command.FindTool("conjure").Run(s, slices.Clone([]string{"msl:-"})); err != nil {
			b.Fatal(err)
		}
	}
}

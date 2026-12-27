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

package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// compareLines are the command lines for the tool "compare", one in each line. The files a.ppm and b.ppm are different, part.miff is a part
// of a.ppm, and the other files have an alpha channel or other colors.
const compareLines = `
a.ppm b.ppm out.ppm
a.ppm a.ppm null:
-metric AE a.ppm b.ppm null:
-metric mepp a.ppm b.ppm null:
-metric psnr a.ppm a.ppm null:
-metric psnr a.ppm b.ppm null:
-metric pdc -fuzz 5% a.ppm b.ppm out.pam
-metric ae -define compare:virtual-pixels=true a.ppm part.miff null:
-metric phash a.ppm b.ppm null:
-metric ncc a.ppm red.ppm null:
-metric phash a.ppm red.ppm null:
-metric rmse -subimage-search a.ppm part.miff out.pam
-metric ncc -subimage-search a.ppm part.miff out.pam
-metric ssim -subimage-search a.ppm part.miff null:
-metric dssim -subimage-search a.ppm part.miff null:
-metric psnr -subimage-search a.ppm part.miff null:
-metric phash -subimage-search a.ppm part.miff null:
-metric mepp -subimage-search a.ppm part.miff null:
-metric pdc -subimage-search a.ppm part.miff null:
-metric pae -subimage-search a.ppm b.ppm null:
-metric ssim -subimage-search b.ppm part.miff null:
-metric rmse -subimage-search -dissimilarity-threshold 0.001 b.ppm part.miff null:
-metric rmse -subimage-search -similarity-threshold 0.9 a.ppm part.miff null:
-metric rmse -subimage-search -similarity-threshold 0.9 +similarity-threshold a.ppm part.miff null:
-subimage-search +subimage-search a.ppm b.ppm null:
-subimage-search part.miff a.ppm null:
-subimage-search -define compare:subimage-overlap=20% part.miff red.ppm null:
-verbose -metric rmse a.ppm b.ppm null:
-verbose -metric ae a.ppm b.ppm out.ppm
-verbose -metric ncc a.ppm b.ppm null:
-verbose -metric mae ink.miff b.ppm null:
-verbose -metric mae ink.miff ink.miff null:
-verbose -metric ssim alpha.miff b.ppm null:
-verbose -metric rmse gray.miff alpha.miff null:
-verbose -metric rmse b.ppm part.miff null:
-verbose -metric ncc -subimage-search b.ppm part.miff out.pam
-verbose a.ppm b.ppm null:
-verbose -metric phash a.ppm b.ppm null:
-precision 3 -metric rmse a.ppm b.ppm null:
-highlight-color blue -lowlight-color none -compose src a.ppm b.ppm out.ppm
-channel G -metric mae a.ppm b.ppm null:
-metric rmse -format %[distortion],%wx%h,%m,%f,%n\n a.ppm b.ppm out.pam
-metric rmse -subimage-search -format %[distortion],%[similarity],%[similarity.offset.x],%[similarity.offset.y] a.ppm part.miff null:
-metric mae ( a.ppm -negate ) b.ppm null:
-metric mae a.ppm -negate b.ppm out.ppm
-metric mae -negate a.ppm b.ppm null:
a.ppm -resize 50% b.ppm -write out.pam null:
a.ppm b.ppm -crop 5x5+1+1 null:
a.ppm b.ppm -identify null:
a.ppm b.ppm red.ppm null:
a.ppm b.ppm red.ppm -delete 0 null:
-quiet -metric ncc a.ppm red.ppm null:
-list metric a.ppm
-metric
a.ppm
a.ppm null:
a.ppm nofile null:
( a.ppm b.ppm null:
a.ppm b.ppm ) null:
-metric foo a.ppm b.ppm null:
-blur 2 a.ppm b.ppm null:
-foo a.ppm b.ppm null:
-list foo
-similarity-threshold x a.ppm b.ppm null:
a.ppm b.ppm nodir/out.ppm
-- a.ppm -- b.ppm null:
`

// messages finds the messages of the two programs. Their texts are not the same.
var messages = regexp.MustCompile(`(?:(?:compare|picmagic): [^\n]*\n)+`)

// TestCompare compares the tool "compare" with the C program, together with its text on stderr.
func TestCompare(t *testing.T) {
	program := reftest.Find(t)
	files := map[string][]string{
		"a.ppm":      {"-size", "12x10", "-seed", "3", "xc:gray", "+noise", "random", "-depth", "8"},
		"b.ppm":      {"a.ppm", "-seed", "9", "-attenuate", "0.2", "+noise", "gaussian", "-depth", "8"},
		"part.miff":  {"a.ppm", "-crop", "5x4+4+3", "+repage"},
		"alpha.miff": {"b.ppm", "-alpha", "set", "-channel", "A", "-evaluate", "set", "60%", "+channel"},
		"gray.miff":  {"alpha.miff", "-colorspace", "gray"},
		"ink.miff":   {"a.ppm", "-colorspace", "cmyk", "-alpha", "set", "-channel", "A", "-evaluate", "set", "70%", "+channel"},
	}
	prepare := func() {
		for _, name := range []string{"a.ppm", "b.ppm", "part.miff", "alpha.miff", "gray.miff", "ink.miff"} {
			program.Run(t, nil, append(files[name], name)...)
		}
	}
	for line := range strings.Lines(strings.TrimSpace(compareLines)) {
		args := append([]string{"compare"}, strings.Fields(line)...)
		compareResults(t, program, args, prepare, func(text string) string {
			if before, _, usage := strings.Cut(text, "Version: "); usage {
				return before // The C program writes its help to stdout.
			}
			return text
		})
		text := func(run func() string) string {
			return inDirectory(t, func() (string, int) {
				prepare()
				return messages.ReplaceAllString(run(), "MESSAGE"), 0
			}).Output
		}
		want := text(func() string { text, _ := program.Messages(args...); return text })
		got := text(func() string {
			var stderr bytes.Buffer
			run(args, strings.NewReader(""), &bytes.Buffer{}, &stderr)
			return stderr.String()
		})
		if usage := strings.Index(got, "Usage"); usage >= 0 {
			got = got[:usage]
		}
		if got != want {
			t.Errorf("%q:\nthe messages are %q\nand not          %q", args, got, want)
		}
	}
}

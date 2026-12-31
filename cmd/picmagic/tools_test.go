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

// messages finds the messages of the two programs. Their texts are not the same.
var messages = regexp.MustCompile(`(?:(?:compare|composite|conjure|montage|stream|picmagic): [^\n]*\n(?: .SAX error[^\n]*\n)?)+`)

// sameTools compares command lines of a tool with the C program, together with the text on stderr.
//
// Parameters:
//   - program: the C program.
//   - tool: the name of the tool.
//   - lines: the command lines without the name of the tool, one in each line.
//   - prepare: makes the files in the current directory.
func sameTools(t *testing.T, program reftest.Program, tool, lines string, prepare func()) {
	t.Helper()
	for line := range strings.Lines(strings.TrimSpace(lines)) {
		args := append([]string{tool}, strings.Fields(line)...)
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

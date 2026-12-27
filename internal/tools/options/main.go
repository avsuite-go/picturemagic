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

// Command options writes command/options.csv and command/names.csv from the C source code. Run it in the top directory of the
// repository.
//
//	go run ./internal/tools/options SOURCE
//
// SOURCE is the directory with the source code of ImageMagick.
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// These expressions find the tables, their lines, and the names of the tables in a list of options.
var (
	tables   = regexp.MustCompile(`(?s)\n  (\w+)\[\] =\s*\{(.*?)\n  \}`)
	lines    = regexp.MustCompile(`\{\s*"([^"]+)",\s*([^,]+),\s*([^,]+),\s*(\w+)\s*\}`)
	selector = regexp.MustCompile(`case (Magick\w+): return\((\w+)\);`)
)

// flags removes the parts of the names of the flags that are always the same.
var flags = strings.NewReplacer("OptionFlag", "", "Flag", "", " ", "", "\n", "")

// hidden has the mark for names that the lists do not show.
var hidden = map[string]string{"MagickTrue": "hidden"}

// line is one entry of a table.
type line struct{ name, value, flags, hidden string }

// main writes the two files.
func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: options SOURCE")
	}
	text, err := os.ReadFile(filepath.Join(os.Args[1], "MagickCore", "option.c"))
	if err != nil {
		log.Fatal(err)
	}
	content := map[string][]line{}
	for _, m := range tables.FindAllSubmatch(text, -1) {
		for _, l := range lines.FindAllSubmatch(m[2], -1) {
			value := strings.TrimPrefix(string(l[2]), "(ssize_t) ")
			content[string(m[1])] = append(content[string(m[1])], line{string(l[1]), value, flags.Replace(string(l[3])), string(l[4])})
		}
	}
	table := map[string]string{} // The table for each constant.
	for _, m := range selector.FindAllSubmatch(text, -1) {
		table[string(m[1])] = string(m[2])
	}

	var options, names bytes.Buffer
	for _, l := range content["CommandOptions"] {
		if strings.HasPrefix(l.name, "-") || strings.HasPrefix(l.name, "+") || strings.Contains("(){}", l.name) {
			fmt.Fprintf(&options, "%s,%s,%s,%s\n", l.name, strings.TrimSuffix(l.value, "L"), l.flags, hidden[l.hidden])
		}
	}
	for _, list := range content["ListOptions"] {
		for _, l := range content[table[list.value]] {
			if list.name != "Command" {
				fmt.Fprintf(&names, "%s,%s,%s,%s\n", strings.ToLower(list.name), l.name, l.value, hidden[l.hidden])
			}
		}
	}
	for name, data := range map[string][]byte{"options.csv": options.Bytes(), "names.csv": names.Bytes()} {
		if err := os.WriteFile(filepath.Join("command", name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

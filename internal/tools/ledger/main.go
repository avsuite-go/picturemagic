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

// Command ledger maintains the file internal/ledger/ledger.csv. Run it in the top directory of the repository.
//
//	go run ./internal/tools/ledger sort                    corrects the order of the lines
//	go run ./internal/tools/ledger summary                 prints the number of parts in each state
//	go run ./internal/tools/ledger update PROGRAM SOURCE   gets the parts from the C program and its source code
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/ledger"
)

const path = "internal/ledger/ledger.csv"

// kinds has the lists of the C program that are in the ledger, in addition to the formats.
var kinds = []string{"command", "colorspace", "compose", "distort", "evaluate", "filter", "function", "interpolate", "kernel",
	"layers", "metric", "morphology", "noise", "statistic", "virtual-pixel"}

// main runs one of the three functions.
func main() {
	log.SetFlags(0)
	entries, err := ledger.Read()
	if err != nil {
		log.Fatal(err)
	}
	switch args := os.Args[1:]; {
	case len(args) == 1 && args[0] == "summary":
		summary(entries)
		return
	case len(args) == 1 && args[0] == "sort":
	case len(args) == 3 && args[0] == "update":
		current, err := parts(args[1], args[2])
		if err != nil {
			log.Fatal(err)
		}
		entries = ledger.Merge(entries, current)
	default:
		log.Fatal("usage: ledger sort | summary | update PROGRAM SOURCE")
	}
	if err := os.WriteFile(path, ledger.Write(entries), 0o644); err != nil {
		log.Fatal(err)
	}
}

// summary prints a table with the number of parts.
//
// Parameters:
//   - entries: the entries of the ledger.
func summary(entries []ledger.Entry) {
	states := []ledger.State{ledger.Done, ledger.Partial, ledger.Todo, ledger.Excluded}
	fmt.Println("| Kind | Done | Partial | To do | Left out |\n|---|---|---|---|---|")
	for _, kind := range append([]string{ledger.FormatKind}, kinds...) {
		fmt.Printf("| %s", kind)
		for _, state := range states {
			n := 0
			for _, e := range entries {
				if e.Kind == kind && e.State == state {
					n++
				}
			}
			fmt.Printf(" | %d", n)
		}
		fmt.Println(" |")
	}
}

// parts returns all parts of ImageMagick.
//
// Parameters:
//   - program: the path to the C program.
//   - source: the directory with the C source code. It has formats that the program does not show, or that need a library.
func parts(program, source string) ([]ledger.Entry, error) {
	modes, err := sourceFormats(source)
	if err != nil {
		return nil, err
	}
	text, err := exec.Command(program, "-list", "format").Output()
	if err != nil {
		return nil, err
	}
	for _, m := range regexp.MustCompile(`(?m)^ *(\S+?)\*? +([r-][w-])[+-] `).FindAllStringSubmatch(string(text), -1) {
		modes[m[1]] = strings.ReplaceAll(m[2], "-", "")
	}
	var entries []ledger.Entry
	for name, m := range modes {
		entries = append(entries, ledger.Entry{Kind: ledger.FormatKind, Name: name, Modes: m})
	}
	for _, kind := range kinds {
		text, err := exec.Command(program, "-list", kind).Output()
		if err != nil {
			return nil, err
		}
		names := strings.Fields(string(text))
		slices.Sort(names)
		for _, name := range slices.Compact(names) {
			entries = append(entries, ledger.Entry{Kind: kind, Name: name})
		}
	}
	return entries, nil
}

// registration finds the name of a format and the code to the next one.
var registration = regexp.MustCompile(`AcquireMagickInfo\(\s*"[^"]*",\s*"([^"]*)"`)

// sourceFormats returns the modes of the formats in the C source code.
//
// Parameters:
//   - source: the directory with the source code.
func sourceFormats(source string) (map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(source, "coders", "*.c"))
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("%s has no formats: %v", source, err)
	}
	modes := map[string]string{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		matches := registration.FindAllSubmatchIndex(text, -1)
		for i, m := range matches {
			end := len(text)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			code, mode := string(text[m[1]:end]), ""
			if strings.Contains(code, "entry->decoder=") {
				mode += "r"
			}
			if strings.Contains(code, "entry->encoder=") {
				mode += "w"
			}
			modes[string(text[m[2]:m[3]])] = mode
		}
	}
	return modes, nil
}

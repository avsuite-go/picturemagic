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

// Command affected prints the packages that a change can break: the packages with changed files and all packages that import them.
//
//	go run ./internal/tools/affected BASE
//
// BASE is a commit or a branch of git. The program compares the current files with the point where the current branch started.
// The output has one package in each line, and is empty if the change is only in documents.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// everything has the files and directories that all packages use.
var everything = []string{"go.mod", "go.sum", "go.work", "go.work.sum", ".github/", "scripts/"}

// manifests has the files that all packages of a module use.
var manifests = []string{"go.mod", "go.sum"}

// listed is the part of the output of "go list" that the program uses.
type listed struct {
	ImportPath                         string
	Dir                                string
	Imports, TestImports, XTestImports []string
}

// main prints the packages.
func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: affected BASE")
	}
	files, err := changed(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	packages, err := list()
	if err != nil {
		log.Fatal(err)
	}
	root, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	for _, name := range affected(packages, root, files) {
		fmt.Println(name)
	}
}

// changed returns the changed files, relative to the top directory of the repository.
//
// Parameters:
//   - base: the commit or branch for the comparison.
func changed(base string) ([]string, error) {
	output, err := exec.Command("git", "diff", "--name-only", "--no-renames", base+"...HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	return strings.Fields(string(output)), nil
}

// list returns all packages of the modules in the workspace.
func list() ([]listed, error) {
	modules, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}/...").Output()
	if err != nil {
		return nil, fmt.Errorf("go list -m: %w", err)
	}
	args := append([]string{"list", "-json=ImportPath,Dir,Imports,TestImports,XTestImports"}, strings.Fields(string(modules))...)
	output, err := exec.Command("go", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var packages []listed
	for decoder := json.NewDecoder(strings.NewReader(string(output))); ; {
		var p listed
		if err := decoder.Decode(&p); errors.Is(err, io.EOF) {
			return packages, nil
		} else if err != nil {
			return nil, err
		}
		packages = append(packages, p)
	}
}

// affected returns the names of the packages that the files can break, in alphabetical order.
//
// Parameters:
//   - packages: all packages.
//   - root: the top directory of the repository.
//   - files: the changed files, relative to root.
func affected(packages []listed, root string, files []string) []string {
	directories := map[string]string{} // The package in each directory.
	importers := map[string][]string{}
	for _, p := range packages {
		directories[p.Dir] = p.ImportPath
		for _, i := range p.Imports {
			importers[i] = append(importers[i], p.ImportPath)
		}
	}
	found := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		if !found[name] {
			found[name] = true
			for _, i := range importers[name] {
				add(i)
			}
		}
	}
	for _, file := range files {
		if strings.HasSuffix(file, ".md") {
			continue
		}
		if slices.ContainsFunc(everything, func(e string) bool {
			return file == e || strings.HasSuffix(e, "/") && strings.HasPrefix(file, e)
		}) {
			for _, p := range packages {
				found[p.ImportPath] = true
			}
			break
		}
		if dir, name := filepath.Split(filepath.Join(root, file)); slices.Contains(manifests, name) {
			for _, p := range packages {
				if strings.HasPrefix(p.Dir+"/", dir) {
					add(p.ImportPath)
				}
			}
			continue
		}
		// A file without a package in its directory, such as test data, is a part of the nearest package above it.
		for dir := filepath.Dir(filepath.Join(root, file)); len(dir) >= len(root); dir = filepath.Dir(dir) {
			if name, ok := directories[dir]; ok {
				add(name)
				break
			}
		}
	}
	// A package that only its tests import can break the tests, but not the packages that import the tested package.
	var names []string
	for _, p := range packages {
		if found[p.ImportPath] || slices.ContainsFunc(slices.Concat(p.TestImports, p.XTestImports), func(i string) bool { return found[i] }) {
			names = append(names, p.ImportPath)
		}
	}
	slices.Sort(names)
	return names
}

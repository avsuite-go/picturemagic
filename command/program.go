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
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/policy"
)

// Main does the work of a program with the command line of PictureMagic, and returns its exit code. The code is the same as that of
// ImageMagick: 1 for an error in an operation, and 11 for an error in the arguments. A tool can have different codes. A program
// selects its options and formats with its imports.
//
// Parameters:
//   - args: the arguments after the name of the program.
//   - stdin, stdout, stderr: the streams.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	rules, err := policy.Load()
	if err == nil {
		s := NewSession(stdin, stdout, stderr)
		s.UsePolicy(rules)
		if b := findBenchmark(args); b.iterations != 1 {
			err = b.run(s, func(s *Session) error { return start(s, args) })
		} else {
			err = start(s, args)
		}
	}
	if err == nil {
		return 0
	}
	exit, special := errors.AsType[ExitError](err)
	if !errors.Is(err, ErrFailed) && !(special && exit.Err == nil) {
		fmt.Fprintf(stderr, "%s: %v\n", Name, err)
	}
	if special {
		return exit.Code
	}
	if _, fatal := errors.AsType[FatalError](err); fatal {
		return 11
	}
	return 1
}

// start does the arguments that show information about the program, the arguments for a tool such as "identify", or a full command
// line.
//
// Parameters:
//   - s: a new session with the security rules.
//   - args: the arguments after the name of the program.
func start(s *Session, args []string) (err error) {
	run, usage := s.Run, Usage
	if len(args) > 0 {
		if t := FindTool(args[0]); t != nil {
			args, usage = args[1:], t.Usage
			run = func(args []string) error { return t.Run(s, args) }
			defer func() {
				if _, special := errors.AsType[ExitError](err); err != nil && !special && t.ErrorCode != 0 {
					err = ExitError{Err: err, Code: t.ErrorCode}
				}
			}()
		}
	}
	first, tool := "", usage != Usage
	if len(args) > 0 {
		first = strings.ToLower(args[0])
	}
	switch {
	case len(args) == 1 && (first == "-version" || first == "--version"):
		return s.Do("-version")
	case len(args) == 1 && (first == "-help" || first == "--help" || first == "-usage"):
		_, err := io.WriteString(s.Stdout, usage)
		return err
	case len(args) == 0 || len(args) == 1 && !tool:
		io.WriteString(s.Stderr, usage)
		return fmt.Errorf("invalid argument '%s'", strings.Join(args, " "))
	case len(args) == 2 && first == "-list":
		return s.Do(first, args[1])
	}
	return run(args)
}

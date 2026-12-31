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

package postscript

import "errors"

// Error is an error of a PostScript program. The value is its name in the language.
type Error string

// These are the errors of the language.
const (
	ErrDictStackUnderflow = Error("dictstackunderflow")
	ErrInvalidAccess      = Error("invalidaccess")
	ErrInvalidExit        = Error("invalidexit")
	ErrInvalidRestore     = Error("invalidrestore")
	ErrInvalidFont        = Error("invalidfont")
	ErrIO                 = Error("ioerror")
	ErrLimitCheck         = Error("limitcheck")
	ErrNoCurrentPoint     = Error("nocurrentpoint")
	ErrRangeCheck         = Error("rangecheck")
	ErrStackOverflow      = Error("stackoverflow")
	ErrStackUnderflow     = Error("stackunderflow")
	ErrSyntax             = Error("syntaxerror")
	ErrTypeCheck          = Error("typecheck")
	ErrUndefined          = Error("undefined")
	ErrUndefinedFile      = Error("undefinedfilename")
	ErrUndefinedResource  = Error("undefinedresource")
	ErrUndefinedResult    = Error("undefinedresult")
	ErrUnmatchedMark      = Error("unmatchedmark")
	ErrMemory             = Error("VMerror")
)

// Error returns the text for the user.
func (e Error) Error() string { return "PostScript: " + string(e) }

// Failure is the error that ended a program.
type Failure struct {
	Err     Error
	Command string // The operator or the name that caused it.
}

// Error returns the text for the user.
func (f *Failure) Error() string { return f.Err.Error() + " in " + f.Command }

// Unwrap returns the error of the language.
func (f *Failure) Unwrap() error { return f.Err }

// These values stop procedures. They are not errors of the program.
var (
	errExit = errors.New("exit")
	errQuit = errors.New("quit")
	// errStop goes to the operator "stopped". The dictionary "$error" has the reason.
	errStop = errors.New("stop")
)

// ErrWork is the error for a program that needs too many steps. The operator "stopped" does not catch it.
var ErrWork = errors.New("PostScript: the program needs too much time")

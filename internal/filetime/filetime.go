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
// language governing permissions and limitations under the License.

// Changed: ported to Go from MagickCore/timer.c in ImageMagick 7.1.2-39.

// Package filetime has the time that goes into files.
package filetime

import (
	"os"
	"strconv"
	"time"
)

// Variable is the name of the environment variable with a constant time, in seconds since 1970. With it, a program always makes the same
// file from the same images.
const Variable = "SOURCE_DATE_EPOCH"

// Fixed returns the constant time. The second result is false if the user did not select one.
func Fixed() (time.Time, bool) {
	seconds, err := strconv.ParseInt(os.Getenv(Variable), 10, 64)
	return time.Unix(seconds, 0).UTC(), err == nil && seconds > 0
}

// Now returns the constant time, or else the current time.
func Now() time.Time {
	if t, found := Fixed(); found {
		return t
	}
	return time.Now().UTC()
}

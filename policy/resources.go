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

// Changed: ported to Go from MagickCore/resource.c, string-private.h and timer-private.h in ImageMagick 7.1.2-39.

package policy

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// ErrLimit is the error for an image or an operation that needs more than a limit permits.
var ErrLimit = errors.New("a resource limit does not permit this operation")

// Unlimited is the value of a resource without a limit.
const Unlimited = math.MaxInt64

// Limit is the name of a resource limit.
type Limit uint8

// These are the limits, in the order of the list of the program.
const (
	Width      Limit = iota // The number of columns of an image.
	Height                  // The number of rows of an image.
	Area                    // The number of pixels of an image. A larger image must agree with the limit Disk.
	ListLength              // The number of images in a file. A file must have less images than this.
	Memory                  // The number of bytes for the samples of an image. See [Resources.CheckImage].
	Map                     // The same, but in a file that ImageMagick maps to memory.
	Disk                    // The same, but in a file.
	Files                   // The number of open files. It has no effect, because the program closes each file immediately.
	Threads                 // The number of processors.
	Throttle                // The pause in milliseconds. It has no effect.
	Time                    // The number of seconds for the program.
	limitCount
)

// limitNames has the names of the limits, without "-".
var limitNames = [limitCount]string{"width", "height", "area", "listlength", "memory", "map", "disk", "file", "thread", "throttle", "time"}

// FindLimit returns the limit with a name, such as "list-length". The function ignores the case, and the characters "-" and "_".
func FindLimit(name string) (Limit, bool) {
	name = strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(name))
	i := slices.Index(limitNames[:], name)
	return Limit(max(i, 0)), i >= 0
}

// environment returns the environment variable with the usual value of the limit, such as MAGICK_LIST_LENGTH_LIMIT.
func (l Limit) environment() string {
	name := strings.ToUpper(limitNames[l])
	if l == ListLength {
		name = "LIST_LENGTH"
	}
	return "MAGICK_" + name + "_LIMIT"
}

// parse reads the value of the limit. An incorrect text gives 0.
func (l Limit) parse(text string) int64 {
	switch {
	case strings.EqualFold(text, "unlimited"):
		return Unlimited
	case l == Time:
		return toInteger(duration(text))
	}
	return toInteger(Size(text))
}

// toInteger changes a number to an integer from 0 to [Unlimited].
func toInteger(v float64) int64 {
	switch {
	case !(v > 0):
		return 0
	case v >= math.MaxInt64:
		return Unlimited
	}
	return int64(v)
}

// Size reads a number with a prefix, such as "512MiB", "8KP" or "1e6". The result is 0 if there is no number.
func Size(text string) float64 {
	v, n := number.Parse(text)
	if n == 0 || n == len(text) {
		return v
	}
	i := strings.IndexByte("KMGTPEZYRQ", text[n])
	switch {
	case i >= 0 && strings.HasPrefix(text[n+1:], "i"):
		return v * math.Pow(1024, float64(i+1))
	case i >= 0:
		return v * math.Pow(1000, float64(i+1))
	case text[n] == 'k':
		return v * 1000
	case text[n] == 'h':
		return v * 100
	}
	return v
}

// periods has the units of time, with their number of seconds.
var periods = []struct {
	name    string
	seconds int64
}{{"year", 31536000}, {"month", 2628000}, {"week", 604800}, {"day", 86400}, {"hour", 3600}, {"minute", 60}}

// duration reads a time, such as "90" or "2 hours", and returns the number of seconds.
func duration(text string) float64 {
	v, n := number.Parse(text)
	unit := strings.ToLower(strings.TrimSpace(text[n:]))
	for _, p := range periods {
		if strings.HasPrefix(unit, p.name) {
			return v * float64(p.seconds)
		}
	}
	return v
}

// FormatTime writes a time with the largest unit that gives an integer, such as "2 hours".
func FormatTime(seconds int64) string {
	for _, p := range periods {
		if seconds != 0 && seconds%p.seconds == 0 {
			return strconv.FormatInt(seconds/p.seconds, 10) + " " + p.name + "s"
		}
	}
	return strconv.FormatInt(seconds, 10) + " seconds"
}

// Resources has the limits of the program. A policy gives the highest permitted values.
type Resources struct {
	limits   [limitCount]int64
	policy   *Policy
	physical int64 // The size of the memory of the computer.
	start    time.Time
}

// NewResources returns the usual limits. The environment variables such as MAGICK_WIDTH_LIMIT and the policy can change them.
//
// Parameters:
//   - p: the policy, or nil.
func NewResources(p *Policy) *Resources {
	r := &Resources{policy: p, physical: physicalMemory(), start: time.Now()}
	const side = math.MaxInt64 / 4 / 64 // The same value as in ImageMagick: the maximum number of samples in a row.
	for i, v := range [limitCount]int64{side, side, 4 * r.physical, Unlimited, r.physical, 2 * r.physical, Unlimited, 768,
		int64(runtime.GOMAXPROCS(0)), 0, Unlimited} {
		l := Limit(i)
		r.Set(l, v)
		if text := os.Getenv(l.environment()); text != "" {
			r.Set(l, l.parse(text))
		}
	}
	return r
}

// physicalMemory returns the size of the memory of the computer, or 8 GiB if it is not known.
func physicalMemory() int64 {
	data, _ := os.ReadFile("/proc/meminfo") // Only Linux has this file.
	for line := range strings.Lines(string(data)) {
		if text, found := strings.CutPrefix(line, "MemTotal:"); found {
			if kib, _ := number.Parse(strings.TrimSpace(text)); kib > 0 {
				return int64(kib) << 10
			}
		}
	}
	return 8 << 30
}

// Get returns the value of a limit.
func (r *Resources) Get(l Limit) int64 { return r.limits[l] }

// Set changes a limit. The result is not larger than the value of the policy.
//
// Parameters:
//   - l: the limit.
//   - v: the new value.
func (r *Resources) Set(l Limit, v int64) {
	name := limitNames[l]
	if l == ListLength {
		name = "list-length"
	}
	if text, found := r.policy.Value(Resource, name); found {
		if l == Throttle {
			v = max(v, l.parse(text))
		} else {
			v = min(v, l.parse(text))
		}
	}
	if l == Threads {
		v = max(min(v, int64(runtime.NumCPU())), 1)
	}
	r.limits[l] = v
}

// Parse changes a limit to the value of a text, such as "512MiB". An incorrect text is an error.
//
// Parameters:
//   - l: the limit.
//   - text: the text.
func (r *Resources) Parse(l Limit, text string) error {
	if !strings.EqualFold(text, "unlimited") {
		v := Size(text)
		if l == Time {
			v = duration(text)
		}
		if !(v >= 0 && v <= math.MaxInt64) {
			return fmt.Errorf("the value '%s' is not correct for a limit", text)
		}
	}
	r.Set(l, l.parse(text))
	return nil
}

// Samples returns the highest number of bytes for the samples of an image.
func (r *Resources) Samples() int64 {
	return min(max(r.limits[Memory], r.limits[Map], r.limits[Disk]), r.physical)
}

// CheckImage returns [ErrLimit] if the program must not make an image. It accepts the same sizes as ImageMagick.
//
// ImageMagick puts the samples of an image into memory, and into a file if the image is larger than the limits Area, Memory and
// Map. This program always uses memory. Thus the image can also not be larger than the memory of the computer.
//
// Parameters:
//   - width, height: the size in pixels. The number of pixels must not be too large for an int64.
//   - bytes: the number of bytes for the samples.
func (r *Resources) CheckImage(width, height int, bytes int64) error {
	if int64(width) > r.limits[Width] || int64(height) > r.limits[Height] {
		return fmt.Errorf("%d×%d pixels: %w", width, height, ErrLimit)
	}
	highest := r.Samples()
	if int64(width)*int64(height) >= r.limits[Area] {
		highest = min(highest, r.limits[Disk])
	}
	if bytes >= highest {
		return fmt.Errorf("%d×%d pixels: %w", width, height, ErrLimit)
	}
	return r.CheckTime()
}

// CheckTime returns [ErrLimit] if the program operates longer than the limit permits.
func (r *Resources) CheckTime() error {
	if int64(time.Since(r.start).Seconds()) > r.limits[Time] {
		return fmt.Errorf("more than %s: %w", FormatTime(r.limits[Time]), ErrLimit)
	}
	return nil
}

// CheckLength returns [ErrLimit] if a file has too many images.
//
// Parameters:
//   - images: the number of images.
func (r *Resources) CheckLength(images int) error {
	if highest := r.limits[ListLength]; highest != Unlimited && int64(images) >= highest {
		return fmt.Errorf("%d images: %w", images, ErrLimit)
	}
	return nil
}

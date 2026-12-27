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

// Changed: ported to Go from OrderedDitherImage and RandomThresholdImage in MagickCore/threshold.c in ImageMagick 7.1.2-39.

package colors

import (
	_ "embed"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Pattern is a small table of limits for [OrderedDither]. The table repeats in the two directions.
type Pattern struct {
	Name        string
	Alias       string // The second name. It is empty if there is no second name.
	Description string

	width   int
	divisor int   // It is larger than all limits.
	limits  []int // The limits of all rows.
}

// patternText has all patterns. An empty line is between two patterns.
//
//go:embed patterns.txt
var patternText string

// Patterns returns all patterns. The caller must not change the slice.
var Patterns = sync.OnceValue(func() []Pattern {
	var result []Pattern
	for _, part := range strings.Split(patternText, "\n\n")[1:] {
		first, rows, _ := strings.Cut(part, "\n")
		f := strings.SplitN(first, " ", 5)
		p := Pattern{Name: f[0], Alias: strings.TrimPrefix(f[1], "-"), Description: f[4]}
		p.width, _ = strconv.Atoi(f[2])
		p.divisor, _ = strconv.Atoi(f[3])
		for _, text := range strings.Fields(rows) {
			limit, _ := strconv.Atoi(text)
			p.limits = append(p.limits, limit)
		}
		result = append(result, p)
	}
	return result
})

// FindPattern returns the pattern with a name or a second name. The second result tells if the name is known. The function ignores
// the case of the letters.
func FindPattern(name string) (Pattern, bool) {
	i := slices.IndexFunc(Patterns(), func(p Pattern) bool {
		return strings.EqualFold(p.Name, name) || p.Alias != "" && strings.EqualFold(p.Alias, name)
	})
	if i < 0 {
		return Pattern{}, false
	}
	return Patterns()[i], true
}

// OrderedDither decreases the number of values of each channel. A pattern selects if a sample becomes the value above it or below it.
//
// Parameters:
//   - m: the image. It does not change.
//   - pattern: the pattern.
//   - levels: the number of values for each selected channel, in the order of the channels. If there are not enough numbers, the
//     channel gets the value of usual. A channel with 0 or 1 does not change.
//   - usual: the number of values for the other channels.
//   - channels: the channels that change.
func OrderedDither(m *raster.Image, pattern Pattern, levels []float64, usual float64, channels raster.Selection) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	n, cells := len(result.Channels()), pattern.divisor-1
	for i, offset := range result.Offsets(channels) {
		steps := usual
		if i < len(levels) {
			steps = levels[i]
		}
		if math.Abs(steps) >= 1 {
			steps--
		}
		if math.Abs(steps) < epsilon {
			continue
		}
		factor := float64(steps*float64(cells)) + 1
		parallel.Rows(result.Height(), func(y, end int) {
			for ; y < end; y++ {
				start := y * pattern.width % len(pattern.limits)
				limits, x := pattern.limits[start:start+pattern.width], 0
				row := result.Row(y)
				for j := offset; j < len(row); j += n {
					position := truncate(scale * float64(row[j]) * factor)
					level := position / cells
					if position-level*cells >= limits[x] {
						level++
					}
					row[j] = float32(float64(level) * raster.Max / steps)
					if x++; x == len(limits) {
						x = 0
					}
				}
			}
		})
	}
	return result, nil
}

// truncate removes the fraction of a number. NaN becomes 0, and a number that is too large becomes the nearest integer.
func truncate(v float64) int {
	switch {
	case v != v:
		return 0
	case v >= math.MaxInt64:
		return math.MaxInt64
	case v <= math.MinInt64:
		return math.MinInt64
	}
	return int(v)
}

// RandomThreshold makes each sample 0 or the maximum value. The limit for each sample is a random number.
//
// Parameters:
//   - m: the image. It does not change.
//   - low, high: a sample below low becomes 0, and a sample above high becomes the maximum value.
//   - o: the settings.
func RandomThreshold(m *raster.Image, low, high float64, o NoiseOptions) (*raster.Image, error) {
	return randomize(m, o, func(random *generator, v float64) float64 {
		switch {
		case v < low:
			return 0
		case v <= high && v <= raster.Max*random.next():
			return 0
		}
		return raster.Max
	})
}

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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39. The rules for chunks that do not agree are those of libpng
// 1.6.43.

package png

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

// The chunks have fractions as integers. This is the integer for 1.
const fixedOne = 100000

// standardGamma is the integer for the exponent 1/2.2.
const standardGamma = 45455

// points has the positions of white, red, green and blue on the chromaticity diagram, in the order of the chunk cHRM. Each
// position has two integers.
type points [8]int32

// standardPoints has the positions for the color space SRGB.
var standardPoints = points{31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000}

// near tells if all positions of two sets are almost the same.
//
// Parameters:
//   - other: the other set.
//   - tolerance: the permitted difference.
func (p *points) near(other *points, tolerance int32) bool {
	for i := range p {
		if d := p[i] - other[i]; d < -tolerance || d > tolerance {
			return false
		}
	}
	return true
}

// possible tells if light of the three colors can make white.
func (p *points) possible() bool {
	for i := 0; i < len(p); i += 2 {
		if p[i] < 0 || p[i+1] < 0 || int64(p[i])+int64(p[i+1]) > fixedOne {
			return false
		}
	}
	at := func(i int) float64 { return float64(p[i]) / fixedOne }
	blueX, blueY := at(6), at(7)
	whiteX, whiteY := at(0)-blueX, at(1)-blueY
	redX, redY, greenX, greenY := at(2)-blueX, at(3)-blueY, at(4)-blueX, at(5)-blueY
	if p[1] < 5 {
		return false
	}
	// The three quantities of light give white. They are the solution of a linear equation.
	area := float64(greenX*redY) - float64(greenY*redX)
	red := (float64(greenX*whiteY) - float64(greenY*whiteX)) / (area * at(1))
	green := (float64(redY*whiteX) - float64(redX*whiteY)) / (area * at(1))
	blue := 1/at(1) - red - green
	const smallest = 1.0 / (math.MaxInt32 / fixedOne)
	return red > smallest && green > smallest && blue > 0 && !math.IsInf(red, 0) && !math.IsInf(green, 0)
}

// primaries returns the positions as fractions.
func (p *points) primaries() *raster.Primaries {
	at := func(i int) raster.Point {
		return raster.Point{X: .00001 * float64(p[i]), Y: .00001 * float64(p[i+1])}
	}
	return &raster.Primaries{White: at(0), Red: at(2), Green: at(4), Blue: at(6)}
}

// colorInfo has the contents of the chunks that tell how the colors look. A file can have several of these chunks. If they do not
// agree, the reader ignores all of them.
type colorInfo struct {
	invalid   bool
	gamma     uint32 // The exponent, or 0. It is also there if the other information is not correct.
	gammaRead bool   // There is a correct chunk gAMA.
	inherited bool   // The exponent is from the animation, and not from the image.
	points    *points
	pointRead bool // There is a chunk cHRM.
	standard  bool // There is a chunk sRGB.
	intent    uint8
	profile   []byte
}

// exponent returns the gamma as a fraction.
func (c *colorInfo) exponent() float64 { return .00001 * float64(c.gamma) }

// addGamma adds the chunk gAMA.
func (c *colorInfo) addGamma(data []byte) {
	if len(data) != 4 || c.invalid {
		return
	}
	gamma := binary.BigEndian.Uint32(data)
	if gamma < 16 || gamma > 625000000 || c.gammaRead {
		c.invalid = true
		return
	}
	if c.standard { // The exponent of SRGB has priority over a different one.
		ratio := math.Floor(standardGamma*fixedOne/float64(gamma) + 0.5)
		if ratio < 0.95*fixedOne || ratio > 1.05*fixedOne {
			return
		}
	}
	c.gamma, c.gammaRead = gamma, true
}

// addPoints adds the chunk cHRM.
func (c *colorInfo) addPoints(data []byte) {
	var p points
	if len(data) != 4*len(p) || c.invalid {
		return
	}
	for i := range p {
		if p[i] = int32(binary.BigEndian.Uint32(data[4*i:])); p[i] < 0 {
			return
		}
	}
	if c.pointRead || !p.possible() || c.points != nil && !p.near(c.points, 100) {
		c.invalid = true
	}
	c.points, c.pointRead = &p, true
}

// addStandard adds the chunk sRGB.
func (c *colorInfo) addStandard(data []byte) {
	if len(data) != 1 || c.invalid {
		return
	}
	if data[0] > 3 || c.standard {
		c.invalid = true
		return
	}
	c.standard, c.intent, c.gamma, c.points = true, data[0], standardGamma, &standardPoints
}

// addProfile adds the chunk iCCP, which has a name and a compressed color profile.
//
// Parameters:
//   - data: the contents of the chunk.
//   - colorType: the type of the colors in the file. The profile must be for the same type.
func (c *colorInfo) addProfile(data []byte, colorType uint8) {
	if len(data) < 81+11 || c.invalid { // The longest name, and the smallest compressed data.
		return
	}
	name := bytes.IndexByte(data, 0)
	if c.standard || name < 1 || name > 79 || name+2 >= len(data) || data[name+1] != 0 {
		c.invalid = true
		return
	}
	profile, _ := inflatePart(data[name+2:], largestText) // Other data after the profile can be damaged.
	if !isProfile(profile, colorType) {
		c.invalid = true
		return
	}
	c.profile = profile[:binary.BigEndian.Uint32(profile)]
}

// isProfile tells if the start of the data is a color profile that a file can contain.
//
// Parameters:
//   - data: the data. There can be other bytes after the profile.
//   - colorType: the type of the colors in the file.
func isProfile(data []byte, colorType uint8) bool {
	if len(data) < 132 {
		return false
	}
	number := func(i int) uint64 { return uint64(binary.BigEndian.Uint32(data[i:])) }
	size, tags := number(0), number(128)
	if size < 132 || size > uint64(len(data)) || data[8] > 3 && size%4 != 0 || size < 132+12*tags || number(64) >= math.MaxUint16 {
		return false
	}
	space, class, connection := string(data[16:20]), string(data[12:16]), string(data[20:24])
	wanted := "GRAY"
	if colorType&bitColor != 0 {
		wanted = "RGB "
	}
	if string(data[36:40]) != "acsp" || space != wanted || class == "abst" || class == "link" ||
		connection != "XYZ " && connection != "Lab " {
		return false
	}
	for i := range int(tags) {
		start, length := number(136+12*i), number(140+12*i)
		if start+length > size {
			return false
		}
	}
	return true
}

// knownIntent returns the intent of a usual profile for SRGB. The second result is false for other profiles.
func knownIntent(profile []byte) (raster.Intent, bool) {
	intent, known := knownProfiles[profileKey{len(profile), crc32.ChecksumIEEE(profile)}]
	return intents[intent], known
}

// intents has the intents in the order of the chunk sRGB.
var intents = [4]raster.Intent{raster.Perceptual, raster.Relative, raster.Saturation, raster.Absolute}

// intentNames has the text for each value of the chunk sRGB.
var intentNames = [4]string{"Perceptual Intent", "Relative Intent", "Saturation Intent", "Absolute Intent"}

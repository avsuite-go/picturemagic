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

package jbig

import "sync"

// These are the bits of the number for [smaller]. Each bit is a pixel near the four pixels that become one pixel. The names tell the row and
// the column in the image with the high resolution.
const (
	nextRight = 1 << iota // The second row and the second column of the four pixels.
	nextLeft
	nextBefore // The column before the four pixels.
	currentRight
	currentLeft
	currentBefore
	aboveRight // The row before the four pixels.
	aboveLeft
	aboveBefore
	resultBefore // The previous result in the same row.
	resultAbove
	resultCorner // The result above the previous one.
)

// reductions tells the color of a pixel in the image with the lower resolution: one bit for each number. It is the table 17 of T.82.
var reductions = [64]uint64{
	0xffffffccffffce88, 0xffffffecffffee80, 0xffffffbeffffffec, 0xffffbeffffffffec, 0xfffffffcffbfec80, 0xfffefefefefffeec,
	0xfffffefbffefffac, 0xffffffffffffffff, 0xff8ec488dca0c480, 0xff7fca00fedcae80, 0xffffed90fffe8280, 0xffff9ec9dffeca00,
	0xffaec88cffce0080, 0xff3f848077ed8200, 0xffafd688ffaec900, 0xffdfffeddfffef97, 0xffee8088fc80c480, 0xff7fca00fed6ae80,
	0xffffec94fffe8680, 0xffffbe49defcce00, 0xfffed8f47fde0080, 0xfe7eec907fec8200, 0xfffff6d8fffe4b00, 0xfedefee4eefeae00,
	0xc98280889080c080, 0xef018a00aa84ae80, 0xffdf0080c8d68280, 0xffed8200ce808a00, 0xfd7890e481860080, 0xfe0800106a800200,
	0xfffc80c0ee840100, 0xffdfcb00cdcf0b16, 0xfffeecccffecc080, 0xffffde88fffeee80, 0xffbffffcfffeef80, 0xfeffbfffffffef48,
	0xfffffefcffbe4880, 0xfffefcfcfeff4600, 0xfffefffeffefff08, 0xffffffffffffffff, 0xffeec488d880c480, 0xff7d8200eed4ae80,
	0xffbecc90feda8380, 0xffff8d95dfec8a00, 0xffaec084ed8e0080, 0xffbe8000f6e80200, 0xff8ad580ffae8300, 0xffdfffdddfffcb17,
	0xfeca808cd880c480, 0xff6d8a00fe94ae80, 0xfffedc50ffde0780, 0xfeffae11dffe8e00, 0xfffe90fc6f860080, 0xfe7ec810fee80200,
	0xfefef4d4ffee0100, 0xfedcfed4eefe8e00, 0x808280889080c080, 0xca018a00aa84ae80, 0xc880009080928280, 0xfec88201ca008a00,
	0xc880808401860080, 0xc800000002000200, 0xfe8a8080c8000100, 0xee8c2a80ce000a00,
}

// smaller returns the color of a pixel in the image with the lower resolution.
//
// Parameters:
//   - number: the pixels near it.
func smaller(number int) uint8 { return uint8(reductions[number>>6] >> (number & 63) & 1) }

// unknown is the value in [predictions] for a pixel that is not certain.
const unknown = 2

// predictions has the values of a pixel that are certain from the pixels before it and from the image with the lower resolution. The first
// index is the position of the pixel in its group of four. The bits of the second index are the pixels in the order of [certainPixels].
type predictions [4][]uint8

// certainPixels has the pixels that can make a value certain: three results above and before the four pixels, their result, and then the
// pixels of the image in the usual order. The result has no bit in [smaller]. For a position, only the pixels before it are known.
var certainPixels = [...]int{resultCorner, resultAbove, resultBefore, 0, aboveBefore, aboveLeft, aboveRight, currentBefore, currentLeft,
	currentRight, nextBefore, nextLeft, nextRight}

// These numbers are positions in [certainPixels].
const (
	certainResult = 3
	certainNext   = 10
)

// certainTargets has the four pixels as positions in [certainPixels]. This is also the number of pixels that are known.
var certainTargets = [4]int{8, 9, 11, 12}

// usualPredictions returns the predictions for the usual method to decrease the resolution. A value is certain if the result is not possible
// with the other value.
var usualPredictions = sync.OnceValue(func() *predictions {
	var p predictions
	for position, target := range certainTargets {
		p[position] = make([]uint8, 1<<target)
		for known := range p[position] {
			number := 0
			for i, bit := range certainPixels[:target] {
				if known>>i&1 != 0 {
					number |= bit
				}
			}
			result := uint8(known >> certainResult & 1)
			zero, one := possible(number, target+1, result), possible(number|certainPixels[target], target+1, result)
			switch {
			case zero && !one:
				p[position][known] = 0
			case one && !zero:
				p[position][known] = 1
			default:
				p[position][known] = unknown
			}
		}
	}
	return &p
})

// possible tells if the subsequent pixels can have values that give a result.
//
// Parameters:
//   - number: the known pixels, for [smaller].
//   - next: the first unknown pixel, as a position in [certainPixels].
//   - result: the result.
func possible(number, next int, result uint8) bool {
	if next == len(certainPixels) {
		return smaller(number) == result
	}
	return possible(number, next+1, result) || possible(number|certainPixels[next], next+1, result)
}

// predictionSize is the number of bytes for the predictions in a file. Each has two bits.
const predictionSize = 1728

// readPredictions reads the predictions of a file.
//
// Parameters:
//   - data: the bytes.
func readPredictions(data []byte) *predictions {
	var p predictions
	n := 0
	for position, target := range certainTargets {
		p[position] = make([]uint8, 1<<target)
		for i := range p[position] {
			p[position][i] = min(data[n/4]>>(6-n%4*2)&3, unknown)
			n++
		}
	}
	return &p
}

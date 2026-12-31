// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 1997-2010 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from defines.h and libraw_types.h in LibRaw 0.22.3.

package libraw

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// integer is the set of the integer types that the decoders use.
type integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// b2i gives 1 for true and 0 for false.
//
// Parameters:
//   - v: the condition.
func b2i(v bool) int {
	if v {
		return 1
	}
	return 0
}

// pick selects one of two values.
//
// Parameters:
//   - cond: the condition.
//   - yes: the value for a true condition.
//   - no: the value for a false condition.
func pick[T any](cond bool, yes, no T) T {
	if cond {
		return yes
	}
	return no
}

// clip limits a value to the range of a 16-bit sample.
//
// Parameters:
//   - v: the value.
func clip(v int) int { return max(0, min(v, 65535)) }

// clip15 limits a value to 15 bits.
//
// Parameters:
//   - v: the value.
func clip15(v int) int { return max(0, min(v, 32767)) }

// ulim limits a value to the range between two bounds that can have any order.
//
// Parameters:
//   - x: the value.
//   - y: one bound.
//   - z: the other bound.
func ulim[T integer | ~float32 | ~float64](x, y, z T) T {
	return max(min(y, z), min(x, max(y, z)))
}

// square multiplies a value by itself. The conversion prevents a fused operation with a following addition.
//
// Parameters:
//   - v: the value.
func square[T integer | ~float32 | ~float64](v T) T { return T(v * v) }

// abs gives the distance of an integer to zero.
//
// Parameters:
//   - v: the value.
func abs[T integer](v T) T {
	if v < 0 {
		return -v
	}
	return v
}

// The next functions are the versions of the math functions with 32-bit
// precision. The argument is x and the second argument, if there is one, is y.
func sqrt32(x float32) float32 { return float32(math.Sqrt(float64(x))) }

func log32(x float32) float32 { return float32(math.Log(float64(x))) }

func abs32(x float32) float32 { return float32(math.Abs(float64(x))) }

func floor32(x float32) float32 { return float32(math.Floor(float64(x))) }

// pow64 calculates a power with a limit for the exponent. The result is 0 if the exponent is larger than 64.
//
// Parameters:
//   - x: the base.
//   - y: the exponent.
func pow64(x, y float32) float32 {
	if y > 64 || y < -64 {
		return 0
	}
	return pow32(x, y)
}

// isNaN tells if a value is not a number.
//
// Parameters:
//   - v: the value.
func isNaN[T ~float32 | ~float64](v T) bool { return v != v }

// isInf tells if a value is infinite.
//
// Parameters:
//   - v: the value.
func isInf[T ~float32 | ~float64](v T) bool { return math.IsInf(float64(v), 0) }

// cString gives the text in front of the first zero byte.
//
// Parameters:
//   - b: the bytes.
func cString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// charAt gives one byte of a text, or zero after its end.
//
// Parameters:
//   - s: the text.
//   - i: the position.
func charAt[T integer](s string, i T) byte {
	if int(i) < 0 || int(i) >= len(s) {
		return 0
	}
	return s[int(i)]
}

// tail gives the text from a position to the end.
//
// Parameters:
//   - s: the text.
//   - i: the position.
func tail[T integer](s string, i T) string {
	if int(i) >= len(s) {
		return ""
	}
	return s[int(i):]
}

// clipText limits the length of a text.
//
// Parameters:
//   - s: the text.
//   - n: the largest length.
func clipText[T integer](s string, n T) string {
	if len(s) > int(n) {
		return s[:int(n)]
	}
	return s
}

// overlay replaces the end of a text from a position.
//
// Parameters:
//   - s: the text.
//   - at: the position.
//   - with: the new end.
func overlay(s string, at int, with string) string {
	if len(s) < at {
		return s
	}
	return s[:at] + with
}

// hasPrefixFold tells if a text starts with a prefix, without regard to case.
//
// Parameters:
//   - s: the text.
//   - prefix: the prefix.
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// containsFold tells if a text contains another one, without regard to case.
//
// Parameters:
//   - s: the text.
//   - sub: the text to find.
func containsFold(s, sub string) bool {
	return indexFold(s, sub) >= 0
}

// hasBytes tells if data starts with the first bytes of a text.
//
// Parameters:
//   - b: the data.
//   - s: the text.
//   - n: the number of bytes.
func hasBytes(b []byte, s string, n int) bool {
	return len(b) >= n && len(s) >= n && string(b[:n]) == s[:n]
}

// copyText writes a text with a zero byte at its end.
//
// Parameters:
//   - b: the buffer.
//   - s: the text.
func copyText(b []byte, s string) {
	n := copy(b, s)
	if n < len(b) {
		b[n] = 0
	} else if n > 0 {
		b[n-1] = 0
	}
}

// atoi reads the number at the start of a text, and gives 0 without one.
//
// Parameters:
//   - s: the text.
func atoi(s string) int {
	s = strings.TrimLeft(s, " \t\r\n")
	n := 0
	if n < len(s) && (s[n] == '-' || s[n] == '+') {
		n++
	}
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.ParseInt(s[:n], 10, 64)
	return int(v)
}

// atof reads the decimal number at the start of a text, and gives 0 without one.
//
// Parameters:
//   - s: the text.
func atof(s string) float64 {
	s = strings.TrimLeft(s, " \t\r\n")
	for n := len(s); n > 0; n-- {
		if v, err := strconv.ParseFloat(s[:n], 64); err == nil {
			return v
		}
	}
	return 0
}

// each calls a function for the numbers from 0, in parallel. A panic of a call continues in the caller.
//
// Parameters:
//   - n: the number of calls.
//   - f: the function. The calls must not write to the same memory.
func each(n int, f func(i int)) {
	var next atomic.Int64
	var group sync.WaitGroup
	var once sync.Once
	var failure any
	for range min(n, runtime.GOMAXPROCS(0)) {
		group.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					once.Do(func() { failure = r })
				}
			}()
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		})
	}
	group.Wait()
	if failure != nil {
		panic(failure)
	}
}

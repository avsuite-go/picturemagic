// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from curves.cpp in LibRaw 0.22.3.

package libraw

import "math"

// cubicSpline sets the tone curve to a smooth line through some points.
//
// Parameters:
//   - px: the positions of the points, from 0 to 65535.
//   - py: the values of the points.
func (lr *libRaw) cubicSpline(px, py []int) {
	n := len(px)
	x, y := make([]float32, n), make([]float32, n)
	slope, step, bend := make([]float32, n), make([]float32, n), make([]float32, n)
	a := make([][]float32, n)
	for i := range a {
		a[i] = make([]float32, n)
		x[i], y[i] = float32(px[i])/65535, float32(py[i])/65535
	}
	for i := n - 1; i > 0; i-- {
		div := x[i] - x[i-1]
		if abs32(div) < 1.0e-15 {
			div = 1
		}
		slope[i], step[i-1] = (y[i]-y[i-1])/div, div
	}
	// The matrix has one line for each inner point, and the last column is the right side.
	for i := 1; i < n-1; i++ {
		a[i][i] = 2 * (step[i-1] + step[i])
		if i > 1 {
			a[i][i-1], a[i-1][i] = step[i-1], step[i-1]
		}
		a[i][n-1] = 6 * (slope[i+1] - slope[i])
	}
	for i := 1; i < n-2; i++ {
		v := a[i+1][i] / a[i][i]
		for j := 1; j <= n-1; j++ {
			a[i+1][j] -= float32(v * a[i][j])
		}
	}
	for i := n - 2; i > 0; i-- {
		var sum float32
		for j := i; j <= n-2; j++ {
			sum += float32(a[i][j] * bend[j])
		}
		bend[i] = (a[i][n-1] - sum) / a[i][i]
	}
	for i := range lr.color.curve {
		at := float32(i) / 65535
		var out float32
		for j := range n - 1 {
			if x[j] <= at && at <= x[j+1] {
				v := at - x[j]
				out = y[j] + float32(((y[j+1]-y[j])/step[j]-(float32(2*step[j]*bend[j])+float32(bend[j+1]*step[j]))/6)*v) + float32(bend[j]*0.5*v*v) + float32((bend[j+1]-bend[j])/(6*step[j])*v*v*v)
			}
		}
		if out > 0 {
			lr.color.curve[i] = uint16(float32(min(out, 1)*65535) + 0.5)
		} else {
			lr.color.curve[i] = 0
		}
	}
}

// The directions of a gamma curve.
const (
	decodeGamma = false // from the stored value to the brightness
	encodeGamma = true  // from the brightness to the stored value
)

// gammaCurve sets the tone curve to a power function that has a line at its start.
//
// Parameters:
//   - power: the exponent, or 0 for a logarithm.
//   - slope: the slope of the line, or 0 for no line.
//   - encode: the direction, encodeGamma or decodeGamma.
//   - white: the position of the value 1.
func (lr *libRaw) gammaCurve(power, slope float64, encode bool, white int) {
	// The line has the end position linear and the end value bright. The offset makes the
	// two parts of the curve continuous.
	var bright, linear, offset float64
	var bound [2]float64
	bound[b2i(slope >= 1)] = 1
	if slope != 0 && (slope-1)*(power-1) <= 0 {
		for range 48 {
			bright = (bound[0] + bound[1]) / 2
			if power != 0 {
				bound[b2i((math.Pow(bright/slope, -power)-1)/power-1/bright > -1)] = bright
			} else {
				bound[b2i(bright/math.Exp(1-1/bright) < slope)] = bright
			}
		}
		linear = bright / slope
		if power != 0 {
			offset = bright * (1/power - 1)
		}
	}
	for i := range lr.color.curve {
		r := float64(i) / float64(white)
		var v float64
		switch {
		case r >= 1:
			lr.color.curve[i] = 0xffff
			continue
		case encode && r < linear:
			v = r * slope
		case encode && power != 0:
			v = float64(math.Pow(r, power)*(1+offset)) - offset
		case encode:
			v = float64(math.Log(r)*bright) + 1
		case r < bright:
			v = r / slope
		case power != 0:
			v = math.Pow((r+offset)/(1+offset), 1/power)
		default:
			v = math.Exp((r - 1) / bright)
		}
		lr.color.curve[i] = uint16(int(0x10000 * v))
	}
}

// linearTable reads the start of the tone curve. The other values are the same as the last one.
//
// Parameters:
//   - length: the number of values in the file.
func (lr *libRaw) linearTable(length uint32) {
	n := min(int(length), len(lr.color.curve))
	if n < 1 {
		return
	}
	lr.readShorts(lr.color.curve[:n])
	for i := n; i < len(lr.color.curve); i++ {
		lr.color.curve[i] = lr.color.curve[n-1]
	}
	lr.color.maximum = uint32(lr.color.curve[pick(n < 0x1000, 0xfff, n-1)])
}

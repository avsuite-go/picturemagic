// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from colorconst.cpp and utils_dcraw.cpp in LibRaw 0.22.3.

package libraw

import "math"

// xyzRgb changes linear sRGB to XYZ.
var xyzRgb = [3][3]float64{
	{0.4124564, 0.3575761, 0.1804375},
	{0.2126729, 0.7151522, 0.0721750},
	{0.0193339, 0.1191920, 0.9503041},
}

// d65White is the white point of daylight.
var d65White = [3]float32{0.95047, 1.0, 1.08883}

// rgbRgb keeps the colors.
var rgbRgb = [3][3]float64{
	{1},
	{0, 1},
	{0, 0, 1},
}

// adobeRgb changes linear sRGB to Adobe RGB.
var adobeRgb = [3][3]float64{
	{0.715146, 0.284856, 0.000000},
	{0.000000, 1.000000, 0.000000},
	{0.000000, 0.041166, 0.958839},
}

// wideRgb changes linear sRGB to the wide gamut RGB of Adobe.
var wideRgb = [3][3]float64{
	{0.593087, 0.404710, 0.002206},
	{0.095413, 0.843149, 0.061439},
	{0.011621, 0.069091, 0.919288},
}

// prophotoRgb changes linear sRGB to ProPhoto RGB.
var prophotoRgb = [3][3]float64{
	{0.529317, 0.330092, 0.140588},
	{0.098368, 0.873465, 0.028169},
	{0.016879, 0.117663, 0.865457},
}

// acesRgb changes linear sRGB to ACES.
var acesRgb = [3][3]float64{
	{0.43968015, 0.38295299, 0.17736686},
	{0.08978964, 0.81343316, 0.09677734},
	{0.01754827, 0.11156156, 0.87089017},
}

// dcip3d65Rgb changes linear sRGB to DCI-P3 with the white point of daylight.
var dcip3d65Rgb = [3][3]float64{
	{0.822488, 0.177511, 0.000000},
	{0.033200, 0.966800, 0.000000},
	{0.017089, 0.072411, 0.910499},
}

// rec2020Rgb changes linear sRGB to Rec. 2020.
var rec2020Rgb = [3][3]float64{
	{0.627452, 0.329249, 0.043299},
	{0.069109, 0.919531, 0.011360},
	{0.016398, 0.088030, 0.895572},
}

// aRGBCoeffRgbARGB changes linear Adobe RGB to linear sRGB.
var aRGBCoeffRgbARGB = [3][3]float64{
	{1.39828313770000, -0.3982830047, 9.64980900741708e-8},
	{6.09219200572997e-8, 0.9999999809, 1.33230799934103e-8},
	{2.17237099975343e-8, -0.0429383201, 1.04293828050000},
}

// rommCoeffRgbRomm changes linear ProPhoto RGB, which is also named ROMM, to linear sRGB.
var rommCoeffRgbRomm = [3][3]float32{
	{2.034193, -0.727420, -0.306766},
	{-0.228811, 1.231729, -0.002922},
	{-0.008565, -0.153273, 1.161839},
}

// useMatrixTo sets the color matrix of the camera from a matrix that gives a different color space.
//
// Parameters:
//   - color: the color state of the file.
//   - toRGB: the matrix that changes the color space to sRGB.
//   - camera: the matrix that changes the colors of the camera to the color space.
func useMatrixTo[T float32 | float64](color *colordata, toRGB, camera *[3][3]T) {
	for i := range 3 {
		for j := range 3 {
			var sum T
			for k := range 3 {
				sum += T(toRGB[i][k] * camera[k][j])
			}
			color.cmatrix[i][j] = float32(sum)
		}
	}
}

// pseudoinverse calculates the pseudoinverse of a matrix, and transposes it.
//
// Parameters:
//   - in: the matrix. It has one row for each color of the camera.
func pseudoinverse(in [][3]float64) (out [4][3]float64) {
	// The work matrix has the product of the transposed matrix and the matrix, and the identity matrix.
	var work [3][6]float64
	for i := range work {
		work[i][i+3] = 1
		for j := range 3 {
			for k := range in {
				work[i][j] += float64(in[k][i] * in[k][j])
			}
		}
	}
	for i := range work {
		if pivot := work[i][i]; math.Abs(pivot) > 0.00001 {
			for j := range work[i] {
				work[i][j] /= pivot
			}
		}
		for k := range work {
			if k == i {
				continue
			}
			factor := work[k][i]
			for j := range work[k] {
				work[k][j] -= float64(work[i][j] * factor)
			}
		}
	}
	for i := range in {
		for j := range 3 {
			for k := range 3 {
				out[i][j] += float64(work[j][k+3] * in[i][k])
			}
		}
	}
	return out
}

// camXyzCoeff calculates the color multipliers, and the matrix that changes the colors of the camera to sRGB.
//
// Parameters:
//   - rgbCam: gets the matrix.
//   - camXyz: the matrix that changes XYZ to the colors of the camera.
func (lr *libRaw) camXyzCoeff(rgbCam *[3][4]float32, camXyz *[4][3]float64) {
	colors := min(lr.id.colors, 4)
	var camRgb [4][3]float64
	for i := range colors {
		sum := 0.0
		for j := range 3 {
			for k := range 3 {
				camRgb[i][j] += float64(camXyz[i][k] * xyzRgb[k][j])
			}
			sum += camRgb[i][j]
		}
		if sum <= 0.00001 {
			camRgb[i] = [3]float64{}
			lr.color.preMul[i] = 1
			continue
		}
		// White must give the same value for each color.
		for j := range 3 {
			camRgb[i][j] /= sum
		}
		lr.color.preMul[i] = float32(1 / sum)
	}
	inverse := pseudoinverse(camRgb[:colors])
	for i := range 3 {
		for j := range colors {
			rgbCam[i][j] = float32(inverse[j][i])
		}
	}
}

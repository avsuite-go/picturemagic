// Copyright (C) 2010, Jacek Gozdz (cuniek@kft.umcs.lublin.pl)
// Copyright 2026 The PictureMagic authors
//
// Redistribution and use in source and binary forms, with or without modification, are permitted under the 3-clause BSD
// license of the DCB code. The file LICENSE.BSD has its text.

// Changed: ported to Go from dcb_demosaic.cpp in LibRaw 0.22.3.

package libraw

// dcb calculates the missing colors with the DCB method of Jacek Gozdz. It makes one picture
// from the horizontal neighbors and one from the vertical neighbors, and uses the better one.
// Then it corrects green with a map of the best directions.
func (lr *libRaw) dcb() {
	width, size := lr.sizes.width, lr.sizes.width*lr.sizes.height
	horizontal, vertical := make([][3]float32, size), make([][3]float32, size)
	lr.borderInterpolate(6)
	for _, p := range []struct {
		out  [][3]float32
		step int
	}{{horizontal, 1}, {vertical, width}} {
		lr.dcbGreen(p.out, p.step)
		lr.dcbRedBlue(p.out, p.step)
	}
	lr.dcbDecide(horizontal, vertical)
	saved := vertical
	for i := range saved {
		saved[i][0], saved[i][2] = float32(lr.image[i][0]), float32(lr.image[i][2])
	}
	lr.dcbColor()
	lr.dcbSmooth()
	lr.dcbMap()
	lr.dcbCorrectContrast()
	for range 3 {
		lr.dcbMap()
		lr.dcbCorrect()
	}
	lr.dcbMap()
	for i := range saved {
		lr.image[i][0], lr.image[i][2] = uint16(saved[i][0]), uint16(saved[i][2])
	}
	lr.dcbColor()
}

// dcbRows calls a function for each second pixel of the rows, in parallel.
//
// Parameters:
//   - border: the number of pixels to skip at each edge.
//   - green: true for the green pixels, false for the red and the blue pixels.
//   - f: the function. Its parameters are the index of the pixel, and the color in the row that
//     is not green.
func (lr *libRaw) dcbRows(border int, green bool, f func(at, c int)) {
	each(max(lr.sizes.height-2*border, 0), func(i int) {
		row := i + border
		col := border + lr.fc(row, border)&1
		c := lr.fc(row, col)
		if green {
			col = border + lr.fc(row, border+1)&1
			c = lr.fc(row, col+1)
		}
		for ; col < lr.sizes.width-border; col += 2 {
			f(row*lr.sizes.width+col, c)
		}
	})
}

// clip32 limits a value to the range of a 16-bit sample, and removes the fraction.
//
// Parameters:
//   - v: the value.
func clip32(v float64) float32 { return float32(clip(int(v))) }

// dcbGreen calculates green for the red and the blue pixels from two neighbors.
//
// Parameters:
//   - out: the memory for the result.
//   - step: the distance of the neighbors.
func (lr *libRaw) dcbGreen(out [][3]float32, step int) {
	lr.dcbRows(2, false, func(at, _ int) {
		out[at][1] = clip32(float64(int(lr.image[at+step][1])+int(lr.image[at-step][1])) / 2)
	})
}

// dcbRedBlue calculates red and blue from the calculated green.
//
// Parameters:
//   - out: the memory for the result. It has the calculated green.
//   - step: the distance of the neighbors from which green comes.
func (lr *libRaw) dcbRedBlue(out [][3]float32, step int) {
	u := lr.sizes.width
	image := lr.image
	lr.dcbRows(1, false, func(at, c int) {
		c = 2 - c
		out[at][c] = clip32(float64(float32(4*out[at][1])-out[at+u+1][1]-out[at+u-1][1]-out[at-u+1][1]-out[at-u-1][1]+
			float32(image[at+u+1][c])+float32(image[at+u-1][c])+float32(image[at-u+1][c])+float32(image[at-u-1][c])) / 4)
	})
	lr.dcbRows(1, true, func(at, c int) {
		for _, d := range [2]int{1, u} {
			if d == step {
				out[at][c] = clip32(float64(int(image[at+d][c])+int(image[at-d][c])) / 2)
			} else {
				out[at][c] = clip32(float64(float32(2*out[at][1])-out[at+d][1]-out[at-d][1]+float32(image[at+d][c])+float32(image[at-d][c])) / 2)
			}
			c = 2 - c
		}
	})
}

// spread4 gives the difference of the largest and the smallest of four values.
//
// Parameters:
//   - a, b, c, d: the values.
func spread4[T int | float32](a, b, c, d T) T { return max(a, b, c, d) - min(a, b, c, d) }

// dcbDecide selects green for each red and blue pixel. The better picture is the one in which
// the differences of the colors are nearer to those of the original pixels.
//
// Parameters:
//   - horizontal, vertical: the two pictures.
func (lr *libRaw) dcbDecide(horizontal, vertical [][3]float32) {
	u := lr.sizes.width
	image := lr.image
	lr.dcbRows(2, false, func(at, c int) {
		d := 2 - c
		spread := func(p [][3]float32) float32 {
			return spread4(p[at+2*u][d], p[at-2*u][d], p[at-2][d], p[at+2][d]) +
				spread4(p[at+1+u][c], p[at+1-u][c], p[at-1+u][c], p[at-1-u][c])
		}
		original := float32(spread4(int(image[at+2*u][c]), int(image[at-2*u][c]), int(image[at-2][c]), int(image[at+2][c])) +
			spread4(int(image[at+1+u][d]), int(image[at+1-u][d]), int(image[at-1+u][d]), int(image[at-1-u][d])))
		best := vertical
		if abs32(original-spread(horizontal)) < abs32(original-spread(vertical)) {
			best = horizontal
		}
		image[at][1] = uint16(best[at][1])
	})
}

// dcbColor calculates red and blue from the final green.
func (lr *libRaw) dcbColor() {
	u := lr.sizes.width
	lr.dcbRows(1, false, func(at, c int) {
		c = 2 - c
		sum := 4 * int(lr.image[at][1])
		for _, d := range [4]int{u + 1, u - 1, -u + 1, -u - 1} {
			sum += int(lr.image[at+d][c]) - int(lr.image[at+d][1])
		}
		lr.image[at][c] = uint16(clip(sum / 4))
	})
	lr.dcbRows(1, true, func(at, c int) {
		for _, d := range [2]int{1, u} {
			p, q := &lr.image[at+d], &lr.image[at-d]
			lr.image[at][c] = uint16(clip((2*int(lr.image[at][1]) - int(p[1]) - int(q[1]) + int(p[c]) + int(q[c])) / 2))
			c = 2 - c
		}
	})
}

// dcbSmooth sets red and blue to the average of the pixels around, with the local contrast of
// green. The function uses the new values of the pixels before.
func (lr *libRaw) dcbSmooth() {
	u := lr.sizes.width
	for row := 2; row < lr.sizes.height-2; row++ {
		for col := 2; col < u-2; col++ {
			at := row*u + col
			var sum [3]int
			for _, d := range [8]int{-1, 1, -u, u, -u - 1, u + 1, -u + 1, u - 1} {
				for c := range sum {
					sum[c] += int(lr.image[at+d][c])
				}
			}
			green := int(lr.image[at][1]) - sum[1]/8
			lr.image[at][0] = uint16(clip(sum[0]/8 + green))
			lr.image[at][2] = uint16(clip(sum[2]/8 + green))
		}
	}
}

// dcbMap sets the fourth channel to 1 where the vertical neighbors are better for green, else to 0.
func (lr *libRaw) dcbMap() {
	u := lr.sizes.width
	each(max(lr.sizes.height-2, 0), func(i int) {
		row := i + 1
		for at := row*u + 1; at < (row+1)*u-1; at++ {
			left, right := int(lr.image[at-1][1]), int(lr.image[at+1][1])
			above, below := int(lr.image[at-u][1]), int(lr.image[at+u][1])
			var vertical bool
			if 4*int(lr.image[at][1]) > left+right+above+below {
				vertical = min(left, right)+left+right < min(above, below)+above+below
			} else {
				vertical = max(left, right)+left+right > max(above, below)+above+below
			}
			lr.image[at][3] = uint16(b2i(vertical))
		}
	})
}

// dcbVertical gives the weight of the vertical direction near a pixel, from 0 to 16.
//
// Parameters:
//   - at: the index of the pixel.
func (lr *libRaw) dcbVertical(at int) int {
	u := lr.sizes.width
	v := func(d int) int { return int(lr.image[at+d][3]) }
	return 4*v(0) + 2*(v(u)+v(-u)+v(1)+v(-1)) + v(2*u) + v(-2*u) + v(2) + v(-2)
}

// dcbCorrect calculates green for the red and the blue pixels again, with the map of the directions.
func (lr *libRaw) dcbCorrect() {
	u := lr.sizes.width
	lr.dcbRows(2, false, func(at, _ int) {
		weight := lr.dcbVertical(at)
		sum := (16-weight)*(int(lr.image[at-1][1])+int(lr.image[at+1][1])) + weight*(int(lr.image[at-u][1])+int(lr.image[at+u][1]))
		lr.image[at][1] = uint16(sum / 32)
	})
}

// dcbCorrectContrast is dcbCorrect with the local contrast of red or blue.
func (lr *libRaw) dcbCorrectContrast() {
	u := lr.sizes.width
	lr.dcbRows(4, false, func(at, c int) {
		weight := lr.dcbVertical(at)
		// side gives twice the value of one direction.
		side := func(d int) int {
			return int(lr.image[at-d][1]) + int(lr.image[at+d][1]) + 2*int(lr.image[at][c]) - int(lr.image[at+2*d][c]) - int(lr.image[at-2*d][c])
		}
		lr.image[at][1] = uint16(clip(((16-weight)*side(1) + weight*side(u)) / 32))
	})
}

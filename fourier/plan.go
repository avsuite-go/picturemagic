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

package fourier

import (
	"math"
	"math/bits"
	"sync"
)

// largest is the largest prime factor that a plan calculates directly. The time for a factor increases with its square.
const largest = 31

// plan calculates the discrete Fourier transform for one length. Several goroutines can use it at the same time.
type plan struct {
	factors []int        // The product of the factors is the length.
	turns   []complex128 // The powers of the root of unity: exp(-2πi·k/n).
	chirp   *chirp       // This is for lengths with a large prime factor. If it is not nil, the plan does not use the factors.
	spare   sync.Pool    // Memory for the steps.
}

// chirp has the data for the algorithm of Bluestein. It uses a transform with a length that is a power of two.
type chirp struct {
	inner  *plan
	factor []complex128 // exp(-πi·k²/n).
	filter []complex128 // The transform of the conjugate factors.
}

// newPlan makes a plan.
//
// Parameters:
//   - n: the length, which is more than 0.
func newPlan(n int) *plan {
	p := &plan{turns: circle(n, n)}
	rest := n
	for _, factor := range []int{4, 2, 3} {
		for rest%factor == 0 {
			p.factors = append(p.factors, factor)
			rest /= factor
		}
	}
	for factor := 5; factor <= largest && rest > 1; factor += 2 {
		for rest%factor == 0 {
			p.factors = append(p.factors, factor)
			rest /= factor
		}
	}
	size := n
	if rest > 1 {
		size = 1 << bits.Len(uint(2*n-2))
		p.chirp = newChirp(n, size)
	}
	p.spare.New = func() any { buffer := make([]complex128, size); return &buffer }
	return p
}

// circle returns the first powers of a root of unity: exp(-2πi·k/n).
//
// Parameters:
//   - count: the number of powers.
//   - n: the number of equal parts of the circle.
func circle(count, n int) []complex128 {
	result := make([]complex128, count)
	for k := range result {
		sin, cos := math.Sincos(-2 * math.Pi * float64(k) / float64(n))
		result[k] = complex(cos, sin)
	}
	return result
}

// newChirp prepares the algorithm of Bluestein.
//
// Parameters:
//   - n: the length of the transform.
//   - size: a power of two that is not less than 2n-1.
func newChirp(n, size int) *chirp {
	c := &chirp{inner: newPlan(size), factor: make([]complex128, n), filter: make([]complex128, size)}
	turns := circle(2*n, 2*n)
	scale := complex(1/float64(size), 0) // The inverse transform does not divide by the length.
	for k := range c.factor {
		c.factor[k] = turns[k*k%(2*n)]
		opposite := conjugate(c.factor[k]) * scale
		c.filter[k] = opposite
		c.filter[(size-k)%size] = opposite
	}
	c.inner.transform(c.filter)
	return c
}

// conjugate returns a number with the opposite imaginary part.
func conjugate(v complex128) complex128 { return complex(real(v), -imag(v)) }

// transform replaces the values with their discrete Fourier transform. It does not divide by the length.
//
// Parameters:
//   - values: the values. Their number is the length of the plan.
func (p *plan) transform(values []complex128) {
	spare := p.spare.Get().(*[]complex128)
	defer p.spare.Put(spare)
	if p.chirp != nil {
		p.chirp.transform(values, *spare)
		return
	}
	from, to := values, *spare
	stride := 1
	for _, factor := range p.factors {
		p.step(to, from, factor, stride)
		from, to = to, from
		stride *= factor
	}
	if len(p.factors)%2 == 1 {
		copy(values, from)
	}
}

// inverse replaces the values with the inverse transform. It does not divide by the length.
//
// Parameters:
//   - values: refer to [plan.transform].
func (p *plan) inverse(values []complex128) {
	for i, v := range values {
		values[i] = conjugate(v)
	}
	p.transform(values)
	for i, v := range values {
		values[i] = conjugate(v)
	}
}

// step does the part of the transform for one factor. This is the algorithm of Stockham, which gives the results in the correct order.
//
// Parameters:
//   - to, from: the destination and the source.
//   - factor: the factor.
//   - stride: the product of the factors before it. This is the number of independent transforms.
func (p *plan) step(to, from []complex128, factor, stride int) {
	n := len(from) / stride
	part := len(from) / factor // The distance between two inputs of a small transform.
	var small [largest]complex128
	for group := range n / factor {
		in, out := from[group*stride:], to[group*stride*factor:]
		turn := group * stride // The step in the powers for each output.
		switch factor {
		case 2:
			w := p.turns[turn]
			for k := range stride {
				a, b := in[k], in[k+part]
				out[k] = a + b
				out[k+stride] = (a - b) * w
			}
		case 4:
			w1, w2, w3 := p.turns[turn], p.turns[2*turn], p.turns[3*turn]
			for k := range stride {
				a, b, c, d := in[k], in[k+part], in[k+2*part], in[k+3*part]
				even, evenDifference := a+c, a-c
				odd, difference := b+d, b-d
				oddDifference := complex(imag(difference), -real(difference)) // This is -i·(b-d).
				out[k] = even + odd
				out[k+stride] = (evenDifference + oddDifference) * w1
				out[k+2*stride] = (even - odd) * w2
				out[k+3*stride] = (evenDifference - oddDifference) * w3
			}
		default:
			for k := range stride {
				for j := range factor {
					small[j] = in[k+j*part]
				}
				for r := range factor {
					sum := small[0]
					for j, at := 1, 0; j < factor; j++ {
						if at += r * part; at >= len(p.turns) {
							at -= len(p.turns)
						}
						sum += small[j] * p.turns[at]
					}
					out[k+r*stride] = sum * p.turns[r*turn]
				}
			}
		}
	}
}

// transform calculates the transform as a convolution.
//
// Parameters:
//   - values: refer to [plan.transform].
//   - spare: memory with the length of the inner transform.
func (c *chirp) transform(values, spare []complex128) {
	clear(spare[len(values):])
	for k, v := range values {
		spare[k] = v * c.factor[k]
	}
	c.inner.transform(spare)
	for k, v := range spare {
		spare[k] = v * c.filter[k]
	}
	c.inner.inverse(spare)
	for k := range values {
		values[k] = spare[k] * c.factor[k]
	}
}

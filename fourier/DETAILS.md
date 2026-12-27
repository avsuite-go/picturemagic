# Technical details of `fourier`

| Function | Option | Calculation |
| --- | --- | --- |
| `Forward` | `-fft`, `+fft` | An image becomes two images with its frequencies. |
| `Inverse` | `-ift`, `+ift` | Two images with frequencies become the original image. |
| `Complex` | `-complex` | Two or four images are complex numbers for a calculation. |

## The algorithm

ImageMagick uses the library FFTW. This package has its own transform in `plan.go`:

- A length with small prime factors uses the algorithm of Stockham, with one step for each factor.
- A length with a prime factor above 31 uses the algorithm of Bluestein. It changes the transform into a convolution. The length of the
  convolution is a power of two.

The input has only real numbers. Thus `spectrum` stores one half of the columns, and one transform calculates two rows.

The four numbers at the frequency 0 and at the highest frequencies have no imaginary part. `forward` sets this part to 0. Without this
step, a small error selects the sign of the phase.

## Tests

The tests compare the results with the definition of the transform and with the C program. The C program must have FFTW for this. If it does
not, the test `TestReference` stops without an error. The script `scripts/build-reference.sh` includes FFTW. The permitted difference is
one part in a million.

## Speed

These are the times for color images on 4 processors.

| Pixels | `Forward` in ms | `Inverse` in ms |
| --- | --- | --- |
| 1920 × 1080 | 200 | 100 |
| 2048 × 2048 | 340 | 170 |
| 1999 × 1009, which has large prime factors | 200 | 140 |

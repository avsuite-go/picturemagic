# Technical details of `fits`

The package reads and writes FITS and FTS. The two names have the same files.

## Reader

- Each plane of samples becomes one gray image. Thus a color image gives three images.
- The samples can be integers with 8, 16, 32 or 64 bits, or floating-point numbers with 32 or 64 bits.
- The smallest number becomes black and the largest number becomes white. The records `DATAMIN` and `DATAMAX` can give other limits.
- The first row in the file is the last row of the image.
- If a second image in the file does not have a record, the value of the first image applies.

## Writer

- An image with only grays has one plane. All others have the three planes red, green and blue. The writer ignores alpha.
- ImageMagick calculates the size of the file from its position in the output. The port always knows this position. Thus a file for the
  standard output has the same bytes as a file with a name.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 7 ms for one plane | 6 ms |
| Gray, or a palette | 7 ms | 7 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/fits`.

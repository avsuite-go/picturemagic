# Technical details of `hdr`

The package reads and writes HDR, the format of the program Radiance.

## Format

- A pixel has a byte for red, green and blue, and one byte for the exponent of the three colors.
- The lines before the pixels can have the color space, the exposure and the primary colors.
- A row can have runs of equal bytes. The reader also accepts rows without them. A row with less than 8 or more than 32767 pixels has no
  runs.

## Writer

- The image must have linear light. The writer converts all other images, as ImageMagick does.
- The writer changes a negative component to 0.
- Blocks of rows make their bytes at the same time in different goroutines. The file does not depend on the number of processors.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 16 ms | 40 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/hdr`.

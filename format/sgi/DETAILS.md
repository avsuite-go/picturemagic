# Technical details of `sgi`

- The rows go from the bottom to the top, and each component has its own rows. A sample has 8 or 16 bits.
- An image with one or two components is gray. As in ImageMagick, the second component has no function.
- The writer compresses images with 8 bits, but not images with 16 bits. `-compress None` prevents the compression.
- Two tables in a compressed file give the position and the length of each row. If the positions are in the usual order, ImageMagick
  looks for the next image directly after the tables. Thus it finds only the first image of a compressed file. The reader does the
  same.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 17 ms | 17 ms |
| Color, compressed | 24 ms | 25 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/sgi`.

# Technical details of `palm`

- A pixel has 1, 2, 4, 8 or 16 bits. The color numbers in a file go from white to black.
- A file can have several images. The distance between two images has a limit of 262,140 bytes. The writer returns `format.ErrLimit`
  for a larger image that is not the last one.
- The writer selects the number of bits from the number of colors. Images with 2 to 16 colors become gray, as in ImageMagick.
- `-compress RLE` writes runs of bytes, and `-compress Fax` writes only the bytes that are different from the row before.
- The writer reduces the colors of an image without a palette to the fixed colors of the system, if 8 bits are sufficient.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| 16 bits | 11 ms | 54 ms |
| 8 bits | 11 ms | 160 ms |

The writer uses most of its time to count and reduce the colors.

Run the benchmarks with `go test -run '^$' -bench . ./format/palm`.

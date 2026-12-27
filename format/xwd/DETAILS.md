# Technical details of `xwd`

ImageMagick reads this format with the library of the X Window System. This package does not need the library.

- The reader accepts images with one bit, with planes, and with 4, 8, 16, 24 or 32 bits for each pixel, in both orders of the bytes.
- If the library has no correct function for a layout, the reader returns `format.ErrUnsupported`. An example is an image with one bit
  for each pixel and a depth of more than one.
- The numbers of the header must have the high byte first, as in ImageMagick.
- The writer makes an image with 8 bits and a palette, or with 24 bits. The format has no alpha.
- The C program of the tests does not have the library. Thus the tests use recorded results. Refer to `internal/formattest/DETAILS.md`.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 28 ms | 14 ms |
| Palette | 15 ms | 3 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/xwd`.

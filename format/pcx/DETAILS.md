# Technical details of `pcx`

The package reads and writes PCX and DCX. A DCX file is a list of PCX images.

- The reader accepts 1, 2, 4 and 8 bits, with 1 to 6 planes. If there is more than one plane and no component, each plane has one bit
  of the color number. As in ImageMagick, the number of bits then has no function.
- An image with one plane and one bit is black and white. The colors in the file have no function.
- Only version 5 has a palette of 256 colors after the pixels.
- A run can continue in the next row, and in the next plane.
- The writer uses a palette of 16 or 256 colors if this is possible. An image with a larger palette becomes a color image.
- If a caller writes more than one image as PCX, the file is a DCX file. The command line writes each image to its own file.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 9 ms | 13 ms |
| Color, compressed | 22 ms | 27 ms |
| Palette | 10 ms | 3 ms |
| Palette, compressed | 15 ms | 7 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/pcx`.

# Technical details of `xpm`

The package reads and writes XPM, PM and PICON. The files are C source code.

- The reader accepts one, two or three characters for each pixel. A color can have different values for different screens. The reader
  uses the value for color screens first.
- The format has its own list of color names. A name that is not in this list is an error.
- The property `xpm:symbolic.NAME` has the symbolic name of the color `NAME`.
- The name of the file becomes the name of the variable. Characters that C does not permit become `_`.
- The XPM writer reduces an image without a palette to 256 colors. The color with the lowest alpha gets the name `None`.
- The PICON writer makes an image not larger than 48×48 pixels, with a fixed set of 30 colors or 16 grays.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Palette | 19 ms | 7 ms |
| Color | not possible | 254 ms |
| Color, as PICON | not possible | 5 ms |

The time to write a color image is the time to reduce its colors.

Run the benchmarks with `go test -run '^$' -bench . ./format/xpm`.

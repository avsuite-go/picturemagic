# Technical details of `format/raw`

A file has only samples and no header. The setting `size` is necessary.

| Names | Contents |
|---|---|
| RGB, RGBA, RGBO, BGR, BGRA, BGRO | Three colors, and alpha or opacity. |
| GRAY, GRAYA | One gray sample, and alpha. |
| CMYK, CMYKA | Four inks, and alpha. |
| YCBCR, YCBCRA | Brightness and two color differences, and alpha. |
| R, G, B, A, O, C, M, Y, K | One component of an image. |
| RGB565 | 16 bits for a pixel. It has only a reader. |
| YUV, UYVY, PAL | Color differences with a lower resolution. |
| BAYER, BAYERA | One color for each pixel, as in the sensor of a camera. |
| MONO, MAP | One bit for a pixel, and a palette with color numbers. |

## Settings

| Setting | Effect |
|---|---|
| `size` | The size in pixels. A number after a plus sign is the number of bytes to skip, as in `640x480+100`. |
| `depth` | The number of bits of a sample for a reader, from 1 to 64. The usual value is 16. |
| `extract` | Reads only an area, such as `50x50+10+20`. The command line sets it for names such as `a.rgb[50x50+10+20]`. |
| `endian` | The order of the bytes. The usual order is `LSB`. YUV always has the high bits first. |
| `interlace` | `none` has the samples of a pixel together, `line` has rows of one component, and `plane` has one component after the other. |
| `sampling-factor` | The number of pixels that use the same color sample in YUV, such as `2x1`. |
| `dither` | The method to reduce the colors for MONO and MAP. |
| `quantum:format` | The value `floating-point` selects floating-point samples. They have 16, 24, 32 or 64 bits. |
| `quantum:minimum`, `quantum:maximum`, `quantum:scale` | The range of floating-point samples. |
| `quantum:polarity` | The value `min-is-white` makes the gray sample 0 white. |

## Special behavior

- The interlace method `partition` uses a file for each component. The port does not have it, and returns `format.ErrUnsupported`.
- ImageMagick writes different orders for BGR, and the port does the same. The order is blue, green, red in pixels and in rows, but red,
  green, blue in planes.
- The writers for one component use the name of the format to select the component. ImageMagick uses the name of the input format, thus
  `a.ppm r:b` writes gray there. This is an error in ImageMagick.
- The readers for one component make a gray image. In ImageMagick, green and blue have no correct value.
- UYVY and MONO files that are too short, and MAP files with a color number that is too high, are errors. ImageMagick gives an image
  with incorrect pixels.
- The BAYER writer writes only the first image, as ImageMagick does. The reader ignores the settings that start with `filter:`.

## Measured speed

The times are for an image of 1920×1080 pixels without a pattern, on a shared server with four processors.

| File | Read | Write |
|---|---|---|
| RGB, 8 bits | 5 ms | 6 ms |
| RGB, 10 bits | 13 ms | 12 ms |
| RGB, 16 bits | 9 ms | 9 ms |
| RGB, 16 bits, planes | 8 ms | 9 ms |
| GRAY, 8 bits | 2 ms | 9 ms |
| RGBA, floating-point, 32 bits | 13 ms | 11 ms |
| YUV, 8 bits | 19 ms | 37 ms |
| UYVY | 5 ms | 11 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/raw`.

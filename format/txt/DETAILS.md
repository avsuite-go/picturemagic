# Technical details of `format/txt`

## Names

| Name | Read | Write | Contents |
|---|---|---|---|
| TXT | yes | yes | A line for each pixel: the position, the samples, the hexadecimal color and the name of the color |
| SPARSE-COLOR | no | yes | The opaque pixels in the form that the option `-sparse-color` reads |
| DEBUG | no | yes | A line for each pixel with the exact samples |
| FTXT | yes | yes | A text for each pixel that agrees with a pattern |

## Rules of the reader

- The first line gives the size, the highest sample and the color space. The highest sample selects the depth.
- Each pixel must have a line. The position in the line has priority over the position of the line.
- The reader ignores a position that is not in the image. A pixel without a line has the background color.
- A percentage is relative to the highest sample.
- A file that ends before the last pixel gives an error. ImageMagick gives a warning and shows a part of the image.
- An image with meta channels gives an error.

## Rules of the writer

- The samples are integers with 8 or 16 bits.
- The option `-channel` changes only the number of the samples in a line, and not which samples these are. ImageMagick has the same
  result.

## Patterns

The setting `ftxt:format` has the pattern for the format FTXT. The usual pattern is `\x,\y:\c\n`. These are the escapes:

| Escape | Text |
|---|---|
| `\x`, `\y` | The position of the pixel |
| `\c`, `\v` | The samples, from 0 to 65535. With `\c`, the reader also accepts the subsequent four forms |
| `\p` | The samples as percentages |
| `\o` | The samples from 0 to 1 |
| `\h` | The samples as hexadecimal integers, such as `#ff` |
| `\f` | The samples as hexadecimal numbers with a fraction. This text is exact |
| `\s`, `\H` | The color as a function, or as a hexadecimal color |
| `\j` | The reader ignores the text before the next character of the pattern. The writer writes nothing |
| `\n`, `\\` | The end of a line, and a backslash |

- The setting `ftxt:chsep` is the character between two samples. The usual character is a comma.
- The reader must have the option `-size`. The option `-colorspace` gives the color space of the numbers, and the usual one is sRGB.
  In ImageMagick, the usual color space is not known.
- The setting `ftxt:hasalpha` tells that the text has alpha samples.
- The reader does not have the setting `ftxt:nummeta`, because an image of the port has no meta channels.
- If the pattern has no position, the pixels are in the usual order. The pixels without a text are black, or transparent.

## Measured speed

The times are for a color image of 1000×1000 pixels with 16 bits, on a shared server with four processors.

| Program | Read | Write |
|---|---|---|
| PictureMagic | 0.29 s | 0.33 s |
| ImageMagick | 0.51 s | 3.3 s |

The writer makes the text of the rows in parallel. It finds the name of a color with a map, and ImageMagick compares the color with
all names.

Run the benchmarks with `go test -run '^$' -bench . ./format/txt`.

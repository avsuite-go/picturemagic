# Technical details of `format/txt`

## Names

| Name | Read | Write | Contents |
|---|---|---|---|
| TXT | yes | yes | A line for each pixel: the position, the samples, the hexadecimal color and the name of the color |
| SPARSE-COLOR | no | yes | The opaque pixels in the form that the option `-sparse-color` reads |

The format TEXT of ImageMagick draws a text file as a picture. The port does not have it, because the port cannot draw text yet.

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

## Measured speed

The times are for a color image of 1000×1000 pixels with 16 bits, on a shared server with four processors.

| Program | Read | Write |
|---|---|---|
| PictureMagic | 0.29 s | 0.33 s |
| ImageMagick | 0.51 s | 3.3 s |

The writer makes the text of the rows in parallel. It finds the name of a color with a map, and ImageMagick compares the color with
all names.

Run the benchmarks with `go test -run '^$' -bench . ./format/txt`.

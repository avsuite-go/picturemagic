# FlashPix files

This package reads and writes the format FPX. ImageMagick uses the library libfpx for this work. This package is a port of
`coders/fpx.c`, with its own code for the structure of the files.

## Files

| File | Contents |
| --- | --- |
| `fpx.go` | The reader: the selection of the size, the tiles and the colors |
| `encode.go` | The writer |
| `properties.go` | The streams with properties, and the numbers of the format |
| `../internal/compound` | The compound files of Windows, which are a small file system in one file |
| `../internal/jpegfile` | JPEG pictures whose tables are in a different place. The TIFF package also uses it. |

## Structure of a file

A file has the image in full size and in smaller sizes. Each size has half of the width and half of the height of the next one. The writer adds
sizes until one tile is sufficient. A tile has 64 x 64 pixels. It has no compression, one color, or JPEG compression.

## Settings

| Setting | Effect |
| --- | --- |
| `file.fpx[0]` | The number selects a size. The smallest size has the number 0. |
| `-size 200x200` | The largest size that the reader selects |
| `-compress jpeg`, `-quality` | The writer uses JPEG compression. Without this setting, there is no compression. |
| `-type truecolor` | The writer does not change a gray image to one channel |

As in ImageMagick, a gray image loses its alpha channel.

## Limits

- The settings for the view, such as a rotation or a contrast, have no effect. The reader gives the image as with `-define fpx:view=true` in
  ImageMagick. The writer does not write them.
- The small sizes in new files use the mean of four pixels. Files of libfpx have small differences from this.

## Tests

The files in `testdata` are from the tests of ImageMagick, and libfpx made them. The file without compression gives the image `rose:` exactly.
The reference program does not contain libfpx. The Python library Pillow 13.0.0 read new files with 256 x 192 pixels and gave the same pixels:
color and gray without compression, color with alpha, and color with JPEG compression. Pillow cannot read JPEG tiles with alpha.

## Speed

An image with 6 million pixels and JPEG compression takes 0.26 seconds to write and 0.20 seconds to read.

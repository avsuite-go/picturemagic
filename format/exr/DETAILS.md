# Technical details of `exr`

The package reads and writes OpenEXR. The module `openexr` of imagelibs handles the file, and this package connects its channels with the
channels of an image. ImageMagick uses the C library OpenEXR for the same task.

## Reader

- The reader uses only the first part of a file. The size of the image is that of the data window.
- The first letter of a name selects the channel: R, G, B, A or Y. The reader ignores the name of a layer if all channels are in this layer.
- If Y is the only channel, the image has the color space `Gray`. If not, the samples of Y go to red.
- The property `exr:meta-channel.N` has the name of each other channel. The port does not keep the samples of these channels.
- A channel that the file does not have is 0. In the C program, the value of such a channel is not constant.
- The samples have linear light, but the image has the color space `sRGB`. Use `-set colorspace RGB` to correct this.
- If a channel has fewer samples than pixels, the samples are together at the start of the rows, as in ImageMagick. The other pixels keep
  the samples of the chunk before.

These files give an error, as in ImageMagick: an image with only one row or one column, a channel with integers, tiles with smaller copies,
deep data, and 54 or more channels. The methods HTJ2K, LJ2K and ZSTD give `format.ErrUnsupported`.

## Writer

- The writer does not convert the colors. The first three components of the image become red, green and blue.
- The samples have the type `half`. The option `-compress` selects the method. All methods of the reader are possible.
- The setting `exr:color-type` selects the channels: `RGB`, `RGBA`, `YC`, `YCA`, `Y`, `YA`, `R`, `G`, `B` or `A`.
- The option `-sampling-factor` with a value such as `4:2:0` or `2x2` selects `YC` or `YCA`. These types need an even width and height.
- ImageMagick gives a warning for a wrong setting and ignores it. The port ignores it without a warning.

The files are the same as those of ImageMagick for no compression, RLE, PIZ, B44 and B44A. For the other methods, the samples are the same but
the bytes are different, because the function Deflate of Go is not that of the C library.

## Tests

The usual C program does not have OpenEXR, thus the results of a C program with this library are in `testdata/magick.zip`. To make the file
again, build ImageMagick with OpenEXR 3.5.5, delete the file, and set the variable `MAGICK_RECORD` to the path of the program for the
tests.

## Measured speed

The times are for a color image of 1920×1080 pixels, on a shared server with four processors.

| Compression | Read | Write |
|---|---|---|
| None | 6 ms | 12 ms |
| RLE | 10 ms | 18 ms |
| PIZ | 20 ms | 31 ms |
| B44 | 10 ms | 27 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/exr`.

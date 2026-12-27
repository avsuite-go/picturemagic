# Technical details of `format/png`

The package reads and writes PNG, PNG00, PNG8, PNG24, PNG32, PNG48 and PNG64. The tests compare the pixels, the metadata, and all
chunks of the written files with the C program.

## Reader

- The reader examines all chunks first, and then the pixels. A damaged chunk that is necessary for the pixels causes an error. The
  reader ignores other damaged chunks, as libpng does.
- A file with a gamma above 0.75 has linear samples. The image then has the color space RGB or LinearGray.
- Texts that start with `Raw profile type` become profiles. Some names, such as `density`, change the metadata of the image, and do
  not become properties.
- `png:ignore-crc` and `png:swap-bytes` have the same effect as in ImageMagick.

## Writer

`count.go` finds the colors of the image, and `plan.go` selects the type and the depth. Without instructions, the result is the
smallest type that does not lose data. `settings.go` reads the options:

| Option | Values |
|---|---|
| `png:format` | `png8` to `png64` |
| `png:color-type` | 0, 2, 3, 4, 6 |
| `png:bit-depth` | 1, 2, 4, 8, 16 |
| `png:compression-level`, `png:compression-strategy`, `png:compression-filter` | 0 to 9, 0 to 4, 0 to 5 |
| `png:exclude-chunks`, `png:include-chunks` | A list of names, such as `date,gama`, or `all`, or `none` |
| `png:preserve-iCCP` | Any value. The writer keeps a color profile for sRGB. |

The first digit of the quality is the compression level, and the second digit is the filter. The usual quality is 75.

## Differences from ImageMagick

The pixels are the same, but these parts of a file can be different:

- The compressed data, because the Go library finds other repetitions. The run-length strategy uses the usual compression.
- `tIME`. The port writes it only if the image has the property `png:tIME`. ImageMagick writes it for all changed images.
- Forced types. In some conditions ImageMagick writes wrong pixels if the user sets `png:color-type=0` or `png:bit-depth`. The port
  writes correct pixels. If the depth is not sufficient for a gray image, the port uses more bits. The function `isWrong` in
  `encode_test.go` has the list.

With `png:color-type=3`, both programs ignore the transparent pixels. Use PNG8 to keep them.

The define `png:preserve-colormap` gives an error.

## Measured speed

The "photographs" are waves with noise, and not real photographs. The times are for images of 1920×1080 pixels with 8 bits, on a shared server with four processors. The times of the C program do
not include its start.

| Image | Read | Read in C | Write | Write in C | Size | Size in C |
|---|---|---|---|---|---|---|
| Color photograph | 50 ms | 48 ms | 108 ms | 1112 ms | 2.79 MB | 2.58 MB |
| Color photograph with alpha | 66 ms | 75 ms | 139 ms | 1504 ms | 3.73 MB | 3.44 MB |
| Drawing with few colors | 12 ms | 18 ms | 31 ms | 87 ms | 52 kB | 34 kB |

The writer divides the filtered rows into parts of 1 MiB. Several processors compress them at the same time, and each part continues
the data of the part before it. Thus the file does not depend on the number of processors, and the parts do not
make it larger.

The Go library needs one level more than zlib for a similar size, thus the writer adds 1 to the levels 1 to 8. The files are still
larger than those of zlib, but only level 9 is better, and it needs two times longer.

Run the benchmarks with `go test -run '^$' -bench . ./format/png`.

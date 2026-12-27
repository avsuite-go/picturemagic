# Technical details of `format/png`

The package reads and writes PNG, PNG00, PNG8, PNG24, PNG32, PNG48, PNG64, and the animations of APNG and MNG. The tests compare
the pixels, the metadata, and all chunks of the written files with the C program.

## Reader

- The reader examines all chunks first, and then the pixels. A damaged chunk that is necessary for the pixels causes an error. The
  reader ignores other damaged chunks, as libpng does.
- A file with a gamma above 0.75 has linear samples. The image then has the color space RGB or LinearGray.
- Texts that start with `Raw profile type` become profiles. Some names, such as `density`, change the metadata of the image, and
  do not become properties.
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

## Differences from ImageMagick for one image

The pixels are the same, but these parts of a file can be different:

- The compressed data, because the Go library finds other repetitions. The run-length strategy uses the usual compression.
- `tIME`. The port writes it only if the image has the property `png:tIME`. ImageMagick writes it for all changed images.
- Forced types. In some conditions ImageMagick writes wrong pixels if the user sets `png:color-type=0` or `png:bit-depth`. The
  port writes correct pixels. If the depth is not sufficient for a gray image, the port uses more bits. The function `isWrong` in
  `encode_test.go` has the list.

With `png:color-type=3`, both programs ignore the transparent pixels. Use PNG8 to keep them.

The define `png:preserve-colormap` gives an error.

## APNG

ImageMagick starts the program FFmpeg for APNG. The port has its own reader and writer, from the PNG specification.

An APNG file starts in the same way as a PNG file. As in ImageMagick, the program then selects the format PNG, which gives only
the first image. Write `apng:` before the name to read all images:

```sh
picmagic apng:photo.png frame.gif
```

`apng_decode.go` gives complete images, with their delays and the number of repetitions. `apng_encode.go` writes them:

- If all images are as large as the page, each of them is a complete image. If not, they are layers, and the writer combines them
  with the function of `-coalesce`.
- Each frame has only the area that is different from the image before it.
- All frames have the same type, depth, and palette, because the format permits only one header. The defines of PNG apply to them.
- If no image has a delay, the file shows 25 images in a second. One image gives a usual PNG file.

These results are different from ImageMagick with FFmpeg:

- ImageMagick repeats some images, or omits them, to get the same time for each image. It also loses the delays. The port does not
  do this.
- FFmpeg reads 8 bits for each sample. The port also reads 16 bits.
- If the type of a file has no alpha channel, an area that the file clears is black in FFmpeg. In the port it is transparent, as
  the specification says.
- ImageMagick does not combine layers before it writes them.

The tests have a simple version of the rules in the specification. If the program `ffmpeg` is on the computer, they also compare
the reader and the writer with ImageMagick. The CI does not have this program.

## MNG

`mng_decode.go` reads a file with one pass over its chunks. The type `animation` keeps the state: the chunks that all images
share, the positions and clips of the objects, the loops, and the frame. Each embedded image goes through the same reader as a PNG
file.

- The result has the layers of the file and not complete frames. Use `-coalesce` to get complete frames.
- `MAGN` makes images larger with the methods 0 to 5.
- The chunks `JHDR`, `DHDR`, `BASI`, `CLON`, `PAST` and `SHOW`, objects above 255, and a `MAGN` chunk for an object other than 0
  give an error.
- The loops can read a maximum of 1,000,000 chunks again. Thus a small damaged file cannot stop the program for a long time.

`mng_encode.go` writes one file from a list of images. Several processors compress the images at the same time. It writes a common
palette and common metadata only one time. `mng:need-cacheoff` adds a chunk that tells a viewer not to keep the images. MNG has no
equivalent of the dispose method "previous", thus this method can give an error. Use `-coalesce` first. JPEG compression also
gives an error, because it needs JNG.

These results are different from ImageMagick:

- After an image with transparent pixels, ImageMagick writes all other images with an alpha channel. The port selects the smallest
  type for each image. The pixels are the same.
- ImageMagick ignores the alpha values of a `tRNS` chunk that all images share. The port uses them, as the MNG specification says.

## Measured speed

The "photographs" are waves with noise, and not real photographs. The times are for images of 1920×1080 pixels with 8 bits, on a
shared server with four processors. The times of the C program do not include its start.

| Image | Read | Read in C | Write | Write in C | Size | Size in C |
|---|---|---|---|---|---|---|
| Color photograph | 50 ms | 48 ms | 108 ms | 1112 ms | 2.79 MB | 2.58 MB |
| Color photograph with alpha | 66 ms | 75 ms | 139 ms | 1504 ms | 3.73 MB | 3.44 MB |
| Drawing with few colors | 12 ms | 18 ms | 31 ms | 87 ms | 52 kB | 34 kB |

The writer divides the filtered rows into parts of 1 MiB. Several processors compress them at the same time, and each part
continues the data of the part before it. Thus the file does not depend on the number of processors, and the parts do not make it
larger.

The Go library needs one level more than zlib for a similar size, thus the writer adds 1 to the levels 1 to 8. The files are still
larger than those of zlib, but only level 9 is better, and it needs two times longer.

The time for a complete run of the programs, with an animation of eight images of 960×540 pixels with noise:

| | Port | C |
|---|---|---|
| Read | 0.11 s | 0.11 s |
| Read and write | 0.26 s | |
| Write | | 0.87 s |
| Size | 7.19 MB | 6.88 MB |

The same measurement for APNG:

| | Port | C with FFmpeg |
|---|---|---|
| Read | 0.17 s | 0.14 s |
| Read MNG and write APNG | 0.24 s | |
| Write | | 1.09 s |
| Size | 7.19 MB | 9.72 MB |

Run the benchmarks with `go test -run '^$' -bench . ./format/png`.

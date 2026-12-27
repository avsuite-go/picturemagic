# Technical details

## Packages

| Package | Contents |
|---|---|
| `raster` | The image type, color spaces, and the change between integers and samples. |
| `transform` | Resize with all filters, crop, trim, extent, turn, mirror, and other changes of size and position. |
| `format` | The list of the formats, detection, limits, and the functions `Decode` and `Encode`. |
| `format/pnm` | PBM, PGM, PPM, PNM, PAM, PFM and PHM. |
| `format/canvas` | XC, CANVAS and NULL, which make images with one color. |
| `format/all` | Registers all formats. |
| `geometry` | Reads the geometry arguments, such as `50%x20+3-4!`, and applies the gravity. |
| `colors` | The names of the colors, and the text form of colors, such as `rgb(255,0,0)`. |
| `cmd/picmagic` | The command-line program. |
| `internal/number` | Reads numbers with the rules of the C library. |
| `internal/reftest` | Compares the port with the C program. |
| `internal/ledger` | The list of all parts of ImageMagick, and which parts the port has. |

## Samples

A sample is a `float32`. The value 0 is no intensity and 65535 is full intensity. Values outside of this range are permitted. This is
the same as in the standard build of ImageMagick (Q16 HDRI). Calculations use `float64`, and round to `float32` when they store a
sample.

A processor can fuse a multiplication and an addition, and the result is then different. The Go compiler does this on arm64, but not
on amd64. To prevent this, put an explicit conversion around the product: `float64(a*b) + c`.

`Image.Pix` has the samples of a pixel one after the other, in the order of `Image.Channels`. A gray image has one color channel.
`Image.ColorOffsets` gives the positions of red, green and blue for all images, so an operation needs no special code for gray.

`Image.Metadata` has the information that is not in the samples: properties, profiles, page, resolution, orientation, animation and
compression. An operation makes its result with `Image.NewLike`, which copies this information. It then changes the parts that are
no longer correct, such as the page after a crop.

`Image.Direct` removes the palette and adds an alpha channel or color channels. Use it for an operation that makes new colors.
`Image.NewFilled` makes an image with one color. `raster.Matcher` has the rule of ImageMagick for colors that are almost equal.

## Resize

`transform.Resize` calculates the weights for each column and each row one time, and then goes through the image two times. The
order of the two steps and the order of the additions are the same as in ImageMagick, because they have an effect on the rounding.
The rows are independent, so all processors work at the same time. The result does not depend on the number of processors.

Do not merge or sort the weights of `transform.Scale`. Their order and small remainders come from the method of ImageMagick.

## Add a format

1. Make the package `format/NAME`. Register each name in `init` with a `format.Format`.
2. In the reader, use `format.Source` for the bytes and `DecodeOptions.NewImage` for the memory. Compare the size of the file with
   the size of the image before you call `NewImage`.
3. Use `raster.Layout` for samples with full bytes.
4. Return an error that wraps `format.ErrCorrupt` for damaged files. Return `format.ErrUnsupported` for a part that is missing. Do
   not write a result that is different from the result of ImageMagick.
5. Set `Format.Single` if a file can have only one image. For a format without files, such as `xc:red`, write `Format.Generate`.
6. Import the package in `format/all`.
7. Add a comparison with the C program, a test with damaged files, a fuzz test and a benchmark. `format/pnm/pnm_test.go` is an
   example.
8. Change the state in `internal/ledger/ledger.csv`.

## Add an operation

1. Make a function in a package for the group, such as `transform` or `colors`. The parameters are the image and the settings. The
   results are a new image and an error. The function does not change its input.
2. Keep the hot loops on rows (`Image.Row`). Work on all channels, and do not make a special function for each color space.
3. Add a comparison with the C program for images with and without alpha, and for gray and color. Add a benchmark.
4. Change the state of the options and operations in the ledger.

`internal/reftest` has functions for this. `Program.Apply` sends an image to the C program without a loss of precision, and
`Kinds` makes the test images. `transform/transform_test.go` is an example.

## Comparison with the C program

```sh
sudo apt-get install zlib1g-dev libbz2-dev libpng-dev libtiff-dev
scripts/build-reference.sh .reference
MAGICK_REFERENCE=$PWD/.reference/bin/magick go test ./...
```

The script builds the pinned version 7.1.2-39. Without the variable, the tests skip the comparisons. CI does the comparisons on
amd64. It does not do them on arm64, because the C compiler fuses operations there and the C program gives other results.

The tests compare samples and metadata. They compare the bytes of a file only for formats without compression, because two correct
programs can compress in different ways. If a result cannot be the same, write the permitted difference in the ledger.

## Ledger

Each line of `internal/ledger/ledger.csv` is one format, option, operation or method of ImageMagick. The states are `todo`,
`partial`, `done` and `excluded`. Partial and excluded lines have a note.

```sh
go run ./internal/tools/ledger summary                 # Print the number of parts in each state.
go run ./internal/tools/ledger sort                    # Correct the order of the lines.
go run ./internal/tools/ledger update PROGRAM SOURCE   # Get the parts of a new version of ImageMagick.
```

## CI

A pull request tests only the changed packages and the packages that import them. `internal/tools/affected` finds them. A change to
`go.mod`, `scripts` or `.github` tests all packages. A merge to `main` tests all packages and builds for Windows, macOS and
WebAssembly. CI keeps the compiled Go packages and the C program between runs.

## Licence rules

- A file with ported code starts with the copyright of ImageMagick Studio LLC and the line `Changed: ported to Go from`, with the
  names of the C files.
- Do not copy code from the FFmpeg port of this organization. Its licence, the LGPL, is not compatible with these rules.
- Libraries that ImageMagick uses, such as libwebp, are in the repository `imagelibs`, with their own licences.

## Measured speed

Benchmarks of `format/pnm` with a color image of 1920×1080 pixels, on a shared server with four processors:

| Samples | Read | Write |
|---|---|---|
| 8 bits | 6.3 ms | 18 ms |
| 16 bits | 18 ms | 23 ms |
| 10 bits | 26 ms | 26 ms |

Run them with `go test -run '^$' -bench . ./format/pnm`.

Benchmarks of `transform` with a color image with alpha of 1920×1080 pixels, on the same type of server:

| Operation | Time |
|---|---|
| Crop to 1000×1000 | 1.8 ms |
| Flip | 4.5 ms |
| Flop, turn by 90 degrees, trim | 9 to 10 ms |
| Splice | 17 ms |
| Extent, with an alpha channel | 32 ms |

Benchmarks of the resize operations with a color image of 1920×1080 pixels without alpha:

| Operation | Time |
|---|---|
| Resize to 800×450 | 7.4 ms |
| Resize to 800×450, with an alpha channel | 13 ms |
| Resize to 3840×2160 | 36 ms |
| Scale to 800×450 | 3.1 ms |
| Sample to 800×450 | 0.6 ms |
| Thumbnail of 160×90 | 1.4 ms |

Run them with `go test -run '^$' -bench . ./transform`.

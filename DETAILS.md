# Technical details

## Packages

| Package | Contents |
|---|---|
| `raster` | The image type, color spaces, and the change between integers and samples. |
| `transform` | Resize with all filters, crop, trim, extent, turn, mirror, and other changes of size and position. |
| `format` | The list of the formats, detection, limits, and the functions `Decode` and `Encode`. |
| `format/pnm` | PBM, PGM, PPM, PNM, PAM, PFM and PHM. |
| `format/bmp` | BMP, BMP2, BMP3, DIB and ICODIB. |
| `format/gif` | GIF and GIF87, with animations. |
| `format/ico` | ICO, CUR, ICON and ICN. |
| `format/internal` | Functions for palettes and for the pixels of Windows bitmaps, which several formats use. |
| `format/png` | PNG and its variants from PNG8 to PNG64. |
| `format/canvas` | XC, CANVAS and NULL, which make images with one color. |
| `format/all` | Registers all formats. |
| `geometry` | Reads the geometry arguments, such as `50%x20+3-4!`, and applies the gravity. |
| `colors` | Changes between color spaces, the reduction of colors, types, depth and contrast, the names of the colors, and the text form of colors, such as `rgb(255,0,0)`. |
| `statistics` | The mean, median, entropy and other values of the samples, the list of the colors, the signature, and the most simple type and depth. |
| `lookup` | The replacement of colors with colors from a table, which is a second image. |
| `layers` | Operations for the images of an animation, such as `Coalesce`. |
| `policy` | The security rules from the file `policy.xml`, and the resource limits. |
| `command` | The options, their order rules, the settings, the names of files, and the percent escapes. |
| `command/operators` | Connects the operations of the library to the options. |
| `cmd/picmagic` | The command-line program. |
| `internal/parallel` | Divides the rows of an image between the processors. |
| `internal/glob` | Compares names with patterns, such as `*.{png,gif}`. |
| `internal/number` | Reads numbers with the rules of the C library. |
| `internal/reftest` | Compares the port with the C program. |
| `internal/ledger` | The list of all parts of ImageMagick, and which parts the port has. |

A package with special behavior or benchmarks has its own `DETAILS.md` in its directory, such as [colors](colors/DETAILS.md). Write
details that are only about one package there. Then changes to different packages do not change the same file.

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

## Add a format

1. Make the package `format/NAME`. Register each name in `init` with a `format.Format`. If several names use one coder of
   ImageMagick, set `Format.Module` to its name. `magick -list coder` shows it.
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
2. Keep the hot loops on rows (`Image.Row`), and use `parallel.Rows` for large images. Work on all channels, and do not make a
   special function for each color space.
3. Add a comparison with the C program for images with and without alpha, and for gray and color. Add a benchmark.
4. Register the option of the command line. See [command](command/DETAILS.md).
5. Change the state of the options and operations in the ledger.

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

# Technical details

## Packages

The comment at the start of each package tells what the package does. This command shows the first sentence of all comments:

```sh
go list -f '{{.ImportPath}}: {{.Doc}}' ./...
```

- `raster` has the image type. All other packages use it.
- `format` and the packages in it read and write files.
- The other packages in the main directory have the operations, with one package for each group.
- `command` has the command line, and `command/operators` connects the operations to it.
- `internal` has the tests against the C program, and the ledger. The ledger tells which parts of ImageMagick the port has.

A package with special behavior or benchmarks has its own `DETAILS.md` in its directory, such as [colors](colors/DETAILS.md). Write
details that are only about one package there. Then changes to different packages do not change the same file.
For the same reason, a new format, option or package does not change `README.md` or this file.

The directory `media` is a separate module, because it contains LGPL code. It adds HEIC and AVIF, and it imports the main module. The main
module must not import it. See [media/DETAILS.md](media/DETAILS.md).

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

## Vector code and assembly

Some functions have faster versions with the vector instructions of the processor. They are in the package `magick/rows` of the repository
[avsuite-go/kernels](https://github.com/avsuite-go/kernels), so other projects can use them also. The program selects the best version:

| Level | Processors | Build |
|---|---|---|
| Assembly | amd64 with AVX2, arm64 | All builds. The tag `purego` removes it |
| Vector package of Go | amd64 with AVX2, arm64, WebAssembly | `GOEXPERIMENT=simd`. The Makefile and CI set it |
| Plain Go | All | All builds |

Go 1.27 has its vector package only with this setting, and a module cannot set it for its users. If your program uses PictureMagic as a
library, set the variable in your build.

All versions give the same bits. Do not use fused operations, and do not change the sequence of the additions.

1. Measure first. Use one processor (`GOMAXPROCS=1`) and all processors, in different runs. If one run measures the two with
   `-cpu 1,4`, the results of the inner benchmarks are all for the last number.
2. In the repository `kernels`, write the plain function in `magick/rows`, and put it in a table from `base/kernel`.
3. Write the vector function with the types of `base/vec`, in a file `*_vector.go` with the constraint
   `goexperiment.simd && (amd64 || arm64 || wasm)`. Add it to the table in `init`. Call `vec.ClearUpperHalves` at its end.
4. Add the function to `magick/rows/rows_test.go`. The test compares all versions with the plain version.
5. Write assembly only if a benchmark shows that it is necessary. Use `*_asm_amd64.s` and `*_asm_arm64.s` with the constraint
   `!purego`. The Go function that calls it must examine the lengths of all lists.

6. After the merge, use `go get github.com/avsuite-go/kernels/magick` with the new commit here. To test the two changes together, add the
   directories `base` and `magick` of your copy to `go.work`, but do not commit this.

`make bench` measures all versions.

Go 1.27 has a fault in builds with the vector package on amd64. When Go interrupts a calculation that is longer than 10 ms, it writes
the upper halves of the vector registers. After that, functions that use fused operations, such as `math.Pow` and `math.Exp`, can be
10 times slower on Intel processors. Thus, in a loop over the samples, use `Pow`, `QuickExp` and `Tanh` of `internal/number`. For
other functions, call `number.ClearUpperHalves` first. The results are the same. To examine an operation, compare its time on one core
with its time when `GODEBUG=asyncpreemptoff=1` is set. The two times must be almost equal. `go test -run '^$' -bench Pow
./internal/number` also shows the fault. The development version of Go saves these registers in a different way, so examine this again
with Go 1.28.

## Add a format

1. Make the package `format/NAME`. Register each name in `init` with a `format.Format`. If several names use one coder of
   ImageMagick, set `Format.Module` to its name. `magick -list coder` shows it.
2. In the reader, use `format.Source` for the bytes and `DecodeOptions.NewImage` for the memory. Compare the size of the file with
   the size of the image before you call `NewImage`.
3. Use `raster.Layout` for samples with full bytes. Use `internal/samples` for other depths and for the settings `quantum:...`.
4. Return an error that wraps `format.ErrCorrupt` for damaged files. Return `format.ErrUnsupported` for a part that is missing. Do
   not write a result that is different from the result of ImageMagick.
5. Set `Format.Single` if a file can have only one image. For a format without files, such as `xc:red`, write `Format.Generate`.
6. Import the package in a new file in `format/all`.
7. Add a comparison with the C program, a test with damaged files, a fuzz test and a benchmark. `format/pnm/pnm_test.go` is an
   example.
8. Write the state in the ledger.

## Add an operation

1. Make a function in a package for the group, such as `transform` or `colors`. The parameters are the image and the settings. The
   results are a new image and an error. The function does not change its input.
2. Keep the hot loops on rows (`Image.Row`), and use `parallel.Rows` for large images. Work on all channels, and do not make a
   special function for each color space.
3. Add a comparison with the C program for images with and without alpha, and for gray and color. Add a benchmark.
4. Register the option of the command line. See [command](command/DETAILS.md).
5. Write the state of the options and operations in the ledger.

`internal/reftest` has functions for this. `Program.Apply` sends an image to the C program without a loss of precision, and
`Kinds` makes the test images. `transform/transform_test.go` is an example.

## Comparison with the C program

```sh
sudo apt-get install zlib1g-dev libbz2-dev libpng-dev libtiff-dev libxml2-dev libfftw3-dev meson nasm ninja-build
scripts/build-reference.sh .reference
MAGICK_REFERENCE=$PWD/.reference/bin/magick go test ./...
```

The script builds the pinned version 7.1.2-39. Without the variable, the tests skip the comparisons. CI does the comparisons on
amd64. It does not do them on arm64, because the C compiler fuses operations there and the C program gives other results.

The tests compare samples and metadata. They compare the bytes of a file only for formats without compression, because two correct
programs can compress in different ways. If a result cannot be the same, write the permitted difference in the ledger.

## Ledger

Each line of `internal/ledger/parts.csv` is one format, option, operation or method of ImageMagick. The files in
`internal/ledger/states` have the states `partial`, `done` and `excluded`. Partial and excluded lines have a note. All other parts have
the state `todo`.

Make a new file in `states` for new work, with the name of the format or the area. Then two pull requests do not change the same file. If
two files have the same part, `done` has priority over `partial`. Remove the old line if it is no longer correct.

```sh
go run ./internal/tools/ledger summary                 # Print the number of parts in each state.
go run ./internal/tools/ledger update PROGRAM SOURCE   # Get the parts of a new version of ImageMagick.
```

## CI

A pull request tests only the changed packages and the packages that import them. `internal/tools/affected` finds them. A change to
`go.mod`, `scripts` or `.github` tests all packages. A merge to `main` tests all packages and builds for Windows, macOS and
WebAssembly. The two workflows use `test.yml` for the tests. On amd64, four jobs divide the packages between them. CI uses the vector
code, and a different job tests the packages that use it with each of the other levels. CI keeps the compiled Go packages and the C program between runs.

The workflow `nightly.yml` replaces the release `nightly` each night at 03:47 UTC. The release has the newest commit of `main` that passed
the workflow `Main`, in the editions `cmd/picmagic` and `media/cmd/picmagic`. Before the release, the workflow starts the programs on each
system. It uses actions of the repository `ffmpeg`, which has
[their description](https://github.com/avsuite-go/ffmpeg/blob/main/DETAILS.md#nightly-releases). They are only build tools, and no code of
them is in the programs. To use a newer version of these actions, change the commit in the workflow.

## Licence rules

- A file with ported code starts with the copyright of ImageMagick Studio LLC and the line `Changed: ported to Go from`, with the
  names of the C files.
- Do not copy code from the FFmpeg port of this organization. Its licence, the LGPL, is not compatible with these rules.
- Libraries that ImageMagick uses, such as libwebp, are in the repository `imagelibs`, with their own licences.

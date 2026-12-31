# Technical details of the module `media`

This is a Go module of its own. The main module never imports it. The file `go.work` joins the two modules for the development.

| Part | Function |
|---|---|
| `cmd/picmagic` | The program with all formats. It uses `command.Main` of the main module. |
| `heic` | The formats HEIC, HEIF, AVIF and AVCI, as a port of `coders/heic.c`. |
| `camera` | The reader for the raw files of digital cameras, as a port of `coders/dng.c`. See [camera/DETAILS.md](camera/DETAILS.md). |
| `pdf` | The reader for the formats PDF, PDFA, AI and EPDF. The writers are in the main module. See [pdf/DETAILS.md](pdf/DETAILS.md). |
| `ps` | The reader for the formats PS, EPS and EPT. The writers are in the main module. See [ps/DETAILS.md](ps/DETAILS.md). |
| `xps` | The reader for the formats XPS and OpenXPS. See [xps/DETAILS.md](xps/DETAILS.md). |
| `djvu` | The reader for DJVU files. See [djvu/DETAILS.md](djvu/DETAILS.md). |
| `dot` | The reader for the diagrams of Graphviz. See [dot/DETAILS.md](dot/DETAILS.md). |
| `lottie` | The reader for dotLottie animations, as a port of `coders/lottie.c`. See [lottie/DETAILS.md](lottie/DETAILS.md). |
| `pcl` | The reader for the format PCL. The writer is in the main module. See [pcl/DETAILS.md](pcl/DETAILS.md). |
| `video` | The reader and the writer for video files, as a port of `coders/video.c`. They use ffmpeg-go. See [video/DETAILS.md](video/DETAILS.md). |
| `internal/libraw` | Decodes raw files, as a port of LibRaw 0.22.3. |
| `internal/djvu` | Decodes the pages of DJVU files. It is a changed copy of go-djvu. |
| `internal/graphviz` | Calculates the layout of diagrams with Graphviz 12.1.2 as a WebAssembly module. |
| `internal/thorvg` | Draws the images of Lottie animations with ThorVG 1.1.4 as a WebAssembly module. |
| `internal/wasm` | Runs WebAssembly modules. The packages `internal/graphviz` and `internal/thorvg` use it. |
| `internal/xps` | Makes a PDF document from an XPS document. |
| `internal/pcl` | Makes a PDF document from a file in the languages PCL 5, HP-GL/2 or PCL XL. |
| `internal/pdffile` | Writes PDF documents, drawing commands and pictures in the memory. |
| `internal/shape` | Paths, matrices and the areas that a pen paints. |
| `internal/typeface` | The shapes of the letters in font files, and the free fonts that replace the fonts of printers. |
| `internal/pages` | Makes images from the pages of a PDF document. The packages `pdf`, `ps`, `xps` and `pcl` use it. |
| `internal/samples` | Decompresses JPEG and JPEG 2000 pictures in documents. |
| `internal/postscript` | The PostScript language. Its package `draw` makes a PDF document from the drawing commands of a program. |
| `internal/heif` | The structure of the files and the conversion of the colors, as a port of libheif 1.23.7. |
| `internal/kvazaar` | The HEVC encoder for one image, as a port of Kvazaar 2.3.2 with its usual settings. |
| `internal/rav1e` | The AV1 encoder for one image, as a port of rav1e 0.8.0 (commit 9bcf74a) with the speeds 8, 9 and 10. |
| `internal/heiftest` | Makes files for the tests from the small pictures in `testdata`. The script `generate.sh` made these pictures. |

A program that uses PictureMagic as a library gets the formats with this import:

```go
import _ "github.com/avsuite-go/picturemagic/media/heic"
```

## How the reader operates

1. `heif.Open` reads the boxes. It finds the images, the metadata and the tracks, and connects them with each other.
2. `Item.Decode` decompresses an image with the packages `hevc`, `dav1d` and `h264` of ffmpeg-go. A grid decompresses its tiles in
   parallel. Then it does the rotation, the mirroring and the clean aperture in the order of the file.
3. `Picture.RGB` changes the colors to RGB. The integer and floating-point methods are the same as in libheif, thus the samples are
   also the same.
4. `heic` copies the samples and the metadata to a `raster.Image`.

If a file has an image sequence, the reader gives its frames. If the major brand tells that the file is an image, it gives the images:
first the primary image, and then the others.

## How the writer operates

1. `newPicture` in `heic` makes integer samples. HEIC files have 8 bits for each sample. AVIF files have 8, 10 or 12 bits.
2. `Picture.Converted` calculates the YCbCr samples and makes the color planes smaller. The methods are the same as in libheif.
3. An encoder compresses the planes. An alpha channel is a second image without color. The type `heif.Encoder` hides the difference
   between the two encoders.
4. `heif.Writer` puts the images, their properties and the metadata in the boxes of a file.

`kvazaar.Encode` makes the data for HEIC:
- It divides the image into squares of 64×64 samples. For each square, it tries blocks from 64×64 to 8×8 samples and 35 types of
  prediction. It keeps the ones with the best relation between quality and size.
- It makes the edges of the blocks smooth, and then corrects the samples with small offsets.
- Each row of squares is independent when two squares of the row above are complete. Thus the rows operate in parallel.

`rav1e.Encode` makes the data for AVIF:

- It calculates the activity of each area. Errors in smooth areas are easier to see, thus these areas get a smaller quantizer.
- It divides the image into not more than 4×4 tiles. The tiles are independent of each other and operate in parallel.
- For each square of 64×64 samples, it tries blocks with different sizes and types of prediction. The speed 8 tries blocks down to
  8×8 samples, the speed 9 down to 16×16, and the speed 10 only 32×32.
- It does not change the decoded picture after the filters, because no other picture uses it. It only writes the strengths of the
  filters.

## Settings

| Setting | Effect |
|---|---|
| `heic:chroma-upsampling` | The value `bilinear` calculates the missing color samples from their neighbors. Usually, the reader copies the nearest one. |
| `heic:depth-image` | Also read the image with the distances. |
| `heic:preserve-orientation` | Do not rotate the image, but write the orientation in its metadata. |
| `heic:primary-image` | Read only the primary image. |

These settings have an effect on the writer:

| Setting | Effect |
|---|---|
| `-quality` | From 1 to 100. The usual value is 50. For HEIC, the value 100 keeps all values of the smaller color planes. |
| `heic:chroma` | The size of the color planes in an AVIF file: `420` (usual), `422` or `444` (all samples). |
| `heic:speed` | The speed of the AVIF encoder, from 0 to 10. The usual value is 8. The values below 8 have the effect of 8. |
| `heic:chroma-downsampling` | The value `average` calculates the color of an area from its YCbCr samples, and not from its RGB samples. |
| `heic:cicp`, `heic:clli` | The meaning of the colors, and the brightness. |
| `heic:preserve-cicp`, `heic:preserve-clli` | The value `false` ignores the properties with these names. |

The properties `heic:cicp` and `heic:clli` give the meaning of the colors and the brightness of the image.

## Limits

The reader examines the size of each image before it decompresses it. It uses `format.Limits`. A file can have 1000 items. An image can
contain other images, but the total work has a limit.

## Differences from the C program

- The reader reads HEVC sequences whose B-frames are references for other frames. The C program gives an error, because libheif does
  not get all frames from libde265.
- For H.264 sequences with B-frames, the samples are the same as those of FFmpeg. The decoder OpenH264 in the C program gives
  different samples in some blocks.
- If the start information of a decoder is damaged, the reader refuses more files than the C program.
- Image items with JPEG, JPEG 2000, VVC or uncompressed data are not supported.
- The reader ignores the settings `heic:max-*`. `format.Limits` has this function.
- The HEIC writer accepts images with more than 8 bits and writes 8 bits. The C program with Kvazaar gives an error for them, unless
  `-depth 8` is there.
- A gray PNG file becomes a gray HEIC file. The C program reads it as an image with a palette and writes color planes.
- For CMYK, Lab and YCbCr images with the quality 100, the C program changes the samples to RGB and back. The writer does not do this.
- The HEIC writer ignores `heic:speed`, because Kvazaar has no such setting in libheif. It refuses the color formats 4:2:2 and 4:4:4.
- The writers refuse the method `sharp-yuv`.
- Without `-quality`, the AVIF writer uses the quality 50. The C program with rav1e uses the quality 0.
- For AVIF files with the quality 100, the C program also uses the quality 0. The port uses the best quality of the encoder.
- The C program writes the samples of an alpha channel with a limited range if `heic:cicp` selects this range. Then opaque pixels become
  partly transparent. With RGB components, it gives an error. The port always writes the full range.
- The C program writes more than one AVIF image as an animation. The port writes them as independent images, the same as for HEIC.
- There is no writer for AVCI.

## Comparison with the C program

The script `scripts/build-reference.sh` builds libheif 1.23.7 with libde265 1.1.3, dav1d 1.6.0, OpenH264 2.6.0, Kvazaar and rav1e.
rav1e needs a Rust compiler.

- Reader: the tests compare approximately 600 files, and all samples and properties are the same. The files have different depths, color
  samples and color numbers, and all types of rotations, grids, overlays, alpha channels and sequences.
- Writer: the tests compare approximately 700 HEIC files and 1700 AVIF files with different sizes, depths, qualities, settings and
  metadata. All bytes are the same.
- Encoders: 444 other images gave the same bytes as the program of Kvazaar, and 300 other images gave the same bytes as rav1e. The tests
  of the two packages have the hashes of 8 images each.

```sh
MAGICK_REFERENCE=$PWD/.reference/bin/magick go test ./media/...
```

## Measured speed

The times are for a color picture of 2048×1024 pixels that has 8 tiles, on a shared server with four processors. The plain C code uses
one processor and no assembly code.

| Format | Port | C program |
|---|---|---|
| AVIF | 72 ms | 70 ms |
| HEIC | 63 ms | 71 ms |

The writers need 1.2 s for an image of 3000×2000 pixels:

| Format | Port | C program | Note |
|---|---|---|---|
| AVIF | 1.2 s | 1.9 s | rav1e has no assembly code here. |
| HEIC | 1.2 s | 0.6 s | Kvazaar uses SIMD instructions. |

No part of the encoders uses more than 25 % of the time. `BenchmarkWrite` in `heic` and `BenchmarkEncode` in the two packages of the
encoders measure this.

The decoders use most of the time of the reader. The benchmark `BenchmarkDecode` in `heic` has the same pictures.

## Licence rules

- `internal/heif` has the LGPL 3.0 or later. Each file names its source files in libheif.
- `internal/libraw` has the LGPL 2.1. The file `demosaic_dcb.go` has the BSD licence with 3 clauses, and `pow32.go` has the MIT licence.
- `heic` and `video` use ffmpeg-go, which has the LGPL 2.1 or later. Do not import the module `gpl` of ffmpeg-go, which has the H.264 encoder.
- `internal/kvazaar` has the BSD licence with 3 clauses.
- `internal/rav1e` has the BSD licence with 2 clauses and the patent licence of the Alliance for Open Media.
- All other files have the ImageMagick License. Do not copy code from these four directories to a different directory.

## Versions

`go.mod` selects a version of the main module and of ffmpeg-go. If a change here uses a new function of the main module, first merge the
change of the main module, and then update the version:

```sh
GOWORK=off go get github.com/avsuite-go/picturemagic@main
```

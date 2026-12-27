# Technical details of the module `media`

This is a Go module of its own. The main module never imports it. The file `go.work` joins the two modules for the development.

| Part | Function |
|---|---|
| `cmd/picmagic` | The program with all formats. It uses `command.Main` of the main module. |
| `heic` | The formats HEIC, HEIF, AVIF and AVCI, as a port of `coders/heic.c`. |
| `internal/heif` | The structure of the files and the conversion of the colors, as a port of libheif 1.23.7. |
| `internal/kvazaar` | The HEVC encoder for one image, as a port of Kvazaar 2.3.2 with its usual settings. |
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

1. `encode` in `heic` changes the image to 8 bits for each sample. It keeps RGB, YCbCr or gray, and an alpha channel.
2. `Picture.Subsampled` calculates the YCbCr samples and makes the color planes smaller (4:2:0). The methods are the same as in libheif.
3. `kvazaar.Encode` compresses the planes. An alpha channel is a second image without color.
   - It divides the image into squares of 64×64 samples. For each square, it tries blocks from 64×64 to 8×8 samples and 35 types of
     prediction. It keeps the ones with the best relation between quality and size.
   - It makes the edges of the blocks smooth, and then corrects the samples with small offsets.
   - Each row of squares is independent when two squares of the row above are complete. Thus the rows operate in parallel.
4. `heif.Writer` puts the images, their properties and the metadata in the boxes of a file.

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
| `-quality` | From 1 to 100. The usual value is 50. The value 100 keeps all values of the smaller color planes. |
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
- The writer accepts images with more than 8 bits and writes 8 bits. The C program with Kvazaar gives an error for them, unless
  `-depth 8` is there.
- A gray PNG file becomes a gray HEIC file. The C program reads it as an image with a palette and writes color planes.
- For CMYK, Lab and YCbCr images with the quality 100, the C program changes the samples to RGB and back. The writer does not do this.
- The writer ignores `heic:speed`, because Kvazaar has no such setting in libheif. It refuses the color formats 4:2:2 and 4:4:4 and the
  method `sharp-yuv`.
- There is no writer for AVIF and AVCI.

## Comparison with the C program

The script `scripts/build-reference.sh` builds libheif 1.23.7 with libde265 1.1.3, dav1d 1.6.0, OpenH264 2.6.0 and Kvazaar.

- Reader: the tests compare approximately 600 files, and all samples and properties are the same. The files have different depths, color
  samples and color numbers, and all types of rotations, grids, overlays, alpha channels and sequences.
- Writer: the tests compare approximately 700 files with different sizes, qualities, settings and metadata. All bytes are the same.
- Encoder: 444 other images gave the same bytes as the program of Kvazaar. The test of the package has the hashes of 8 images.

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

The writer needs 1.2 s for an image of 3000×2000 pixels. The C program needs 0.6 s, but Kvazaar then uses SIMD instructions. The rows of
squares operate in parallel, and no part of the encoder uses more than 20 % of the time. `BenchmarkWrite` in `heic` and
`BenchmarkEncode` in `internal/kvazaar` measure this.

The decoders use most of the time of the reader. The benchmark `BenchmarkDecode` in `heic` has the same pictures.

## Licence rules

- `internal/heif` has the LGPL 3.0 or later. Each file names its source files in libheif.
- `internal/kvazaar` has the BSD licence with 3 clauses.
- All other files have the ImageMagick License. Do not copy code from these two directories to a different directory.

## Versions

`go.mod` selects a version of the main module and of ffmpeg-go. If a change here uses a new function of the main module, first merge the
change of the main module, and then update the version:

```sh
GOWORK=off go get github.com/avsuite-go/picturemagic@main
```

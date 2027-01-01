# FLIF files

This package reads and writes the format FLIF. ImageMagick uses the library libflif for this work. The package is a port of
`coders/flif.c`, with its own code for the compressed data.

## Files

| File | Contents |
| --- | --- |
| `flif.go` | The conversion between images and planes of samples, the metadata, and the settings |
| `internal/codec/decode.go` | The header, and the steps of the reader |
| `internal/codec/encode.go` | The steps of the writer, and the selection of the transforms |
| `internal/codec/coder.go` | The range coder, which writes bits with different chances, and the code for numbers |
| `internal/codec/tree.go` | The trees that select the chances for a pixel |
| `internal/codec/lesson.go` | The calculation of a tree from the pixels, for the writer |
| `internal/codec/scan.go` | The order of the pixels without interlacing |
| `internal/codec/zoom.go` | The order of the pixels with interlacing, and the calculation of pixels that are not in the file |
| `internal/codec/transform.go`, `buckets.go`, `colors.go` | The transforms of the samples, and the ranges of the samples after them |
| `internal/codec/checksum.go` | The checksum |

## One code for the two directions

The reader is a port of the decoder of FLIF 0.3, which has the Apache License 2.0. The encoder of FLIF has a different license, thus the
writer does not use it. The writer uses the functions of the reader: each function gets the value to write, and returns the value in the file.
Thus the two directions always agree.

## Settings

| Setting | Effect |
| --- | --- |
| `-quality` before the file to read | The reader stops when it has this percentage of the pixels, and calculates the others |
| `-quality` before the file to write | A value below 100 permits small errors, except in alpha. The errors are larger for smaller values. |
| `-interlace plane` | The writer uses interlacing. Then a part of the file is sufficient for a preview. |

Without the setting `-quality`, the writer makes files without loss. It also does this for a picture with at most 512 colors, because a
list of the colors makes a smaller file.

## Behavior

- As in ImageMagick, the colors of fully transparent pixels are not in new files.
- The reader and the writer keep the color profile and the metadata. ImageMagick does not.
- An incomplete file with interlacing gives an approximate picture. An incomplete file without interlacing gives an error.
- Some builds of libflif calculate the checksum with a different order of the bytes. The reader accepts the two checksums.
- The writer does not use the transform for changes of the order of the planes.

## Tests

The files in `testdata` are from a program with libflif. Each file has a checksum of its pixels, and the reader examines it. Three more files
gave the correct pixels, but they are too large for the repository. One of them was an animation with 94 images.

The other tests write files with all transforms and read them again. No file from a different program was available for the transform that
uses pixels of earlier images (`Frame_Lookback`), and for the transform `PermutePlanes`.

## Speed

This table is for a picture of 1200 x 800 pixels that is similar to a photo, on a Xeon with 2.3 GHz and 4 cores. The reader uses one core, and the
writer uses more cores only for the trees.

| Work | Time |
| --- | --- |
| Read, without or with interlacing | 0.38 s |
| Write | 1.1 s |
| Write with interlacing | 1.2 s |

The search for the trees needs most of the time of the writer. It uses at most 262144 samples of each plane, thus the time does not increase
in the same ratio as the size of the picture.

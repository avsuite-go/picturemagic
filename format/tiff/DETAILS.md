# Technical details of `format/tiff`

The names are TIFF, TIF, TIFF64, PTIF and GROUP4. TIFF64 writes BigTIFF files, which can be larger than 4 GB. PTIF also writes
smaller copies of the image. GROUP4 has only the compressed data of a facsimile, thus the reader needs the setting `size`.

## Structure

| Part | Function |
|---|---|
| `internal/ifd` | Reads and writes the directories and the tags. |
| `internal/lerc` | The compression LERC. |
| `internal/codec` | The compressions and the predictors. A table connects the number of a method to its functions. |
| `page.go` | Changes a directory to a checked description of the image. |
| `decode.go`, `pixels.go`, `ycbcr.go` | Read the strips or the tiles, and change the bytes to samples. |
| `encode.go`, `pack.go`, `pyramid.go` | Select the tags, change the samples to bytes, and write the blocks. |
| `layers.go` | Layers of Photoshop. |
| `metadata.go`, `exif.go` | Properties, profiles, Exif and GPS. |

The reader and the writer do the work for the blocks (strips or tiles) in parallel, with `parallel.Tasks`.

## Compressions

| Method | Read | Write |
|---|---|---|
| None, PackBits, LZW, Deflate, LZMA, Zstandard, JPEG, WebP, LERC | Yes | Yes |
| Group 3 and Group 4 facsimile | Yes | Yes |
| RLE facsimile (two methods), old LZW, NeXT, ThunderScan, PixarLog, SGILog, SGILog24, JBIG | Yes | No |
| Old JPEG (method 6) | No | No |

Deflate, LZMA and Zstandard use the Go modules `klauspost/compress` and `ulikunitz/xz`. JPEG and WebP use the modules of
`avsuite-go/imagelibs`.

JPEG has 8 bits for each sample, and the reader also accepts 12 bits. The setting `tiff:jpeg-tables-mode` selects the tables that
are only one time in the file: 1 for quantization, 2 for Huffman, 3 for the two (default), and 0 for none. WebP has three or four
samples of 8 bits. From a quality of 100, WebP has no loss.

LERC is in the package `internal/lerc`, a port of the C++ library of Esri. The samples can have 8, 16, 32 or 64 bits. The writer has
no loss, and its files are identical to those of the C++ library. The reader accepts the versions 2 to 6, and also Deflate or
Zstandard around the data. It does not read these data, which libtiff does not write:

- Version 1.
- Floating-point numbers with Huffman codes, from version 6.

If the alpha channel has only the values 0 and 255, LERC stores it as a mask. Then the file does not have the colors of the
transparent pixels.

The reader of JBIG comes from the recommendations ITU-T T.82, T.81 and T.88. It contains no code of other programs. It reads images
with one resolution and one plane, which are the only ones that libtiff writes. It does not read data where the adaptive pixel is in
a previous row. As in libtiff, the bits of the data are in the opposite order if the tag for the order of the bits has its default
value. There is no writer, because the C program also cannot write JBIG data in a TIFF file.

## Layers of Photoshop

A file with one image can have layers of Photoshop in the tag 37724. The reader puts the layers after the image, if the setting
`tiff:ignore-layers` is not there. With the setting `tiff:write-layers=true`, the writer uses the first image as the full picture, and
the other images as its layers. The file `layers.go` connects this package to `format/psd`, which has the format of the layers.

The picture and the layers have the same color space, depth and palette. JPEG and WebP cannot have a palette, and layers for JPEG
have 8 bits. The writer gives an error for layers with floating-point samples. PTIF files have no layers. If the
reader finds an error in the layers, it gives only the picture.

## Parts that are missing

- Old JPEG compression (method 6).
- The reader does not send files of cameras, such as DNG, to a different reader.
- The number of bits must be the same for all samples of a pixel. Integers with 64 bits are not possible. The C program does not
  read them.

## Differences from the C program

The reader and the writer give the same samples, metadata and tags as ImageMagick 7.1.2-39 with libtiff 4.5.1, but with these
exceptions. For each of them, the result of the C program is not correct or not sufficient.

Reader:

- The C program turns some images in memory, but it also keeps the orientation tag: facsimiles of Group 3, YCbCr and LogLuv. The
  port does not turn an image.
- If 0 is white, the port always inverts the samples. The C program does not do it if there are more samples or separate planes.
- The alpha channel is the first additional sample that has alpha. The C program always uses the first additional sample. The port
  ignores the other additional samples.
- For SGILog without color, the port gives a gray image. The C program puts the logarithm into the red channel.
- For PixarLog with one or two samples in a pixel, the C program does not add the differences correctly.
- For RLE facsimiles with an alignment of 16 bits, the C program loses its position after some rows.
- For JPEG in tiles, the C program multiplies the colors by the alpha channel, and it changes CMYK to RGB. The port gives the
  samples of the file.
- The C program reads JPEG data with 12 bits only if its library has this function.
- For YCbCr, the port also reads blocks of 1×4 and 2×4 pixels. For tiles with blocks of 4×4 pixels, the C program reads incorrect
  data at the right side of the image.
- The setting `tiff:ignore-tags` applies to all tags. In the C program, it has no effect on the tags that libtiff knows.
- The C program inverts the inks in the layers of CMYK files.
- If data are damaged, the port gives an error. The C program sometimes gives a part of the image.

Writer:

- For tiles with samples that do not use full bytes, the C program writes damaged rows.
- For floating-point samples with the high byte first, the C program writes damaged data with LZW, Deflate and Zstandard.
- For floating-point samples with the high byte first, LERC in the C program loses some samples. The port gives an error if this
  occurs.
- For a depth of 64 bits, the port writes integers with 32 bits. The C program cannot read its own files.
- If the full picture is gray, the C program removes the colors of the layers. The port writes a color file.
- With RLE compression, the C program writes layers that no program can read.
- For layers with JPEG compression and more than 8 bits, the C program writes an incorrect number of bits.
- With the setting `quantum:format=floating-point`, the port writes the colors of a palette image, and not the indexes.
- The compressed bytes can be different, because other libraries make them. The data for GROUP4 are identical.

## Selection of the algorithms

These are the speeds for synthetic data of 2 MB with small differences, which are similar to a photograph after the predictor. The
sizes of the files are almost equal.

| Operation | `compress/zlib` | `klauspost/compress/zlib` |
|---|---|---|
| Read | 141 MB/s | 325 MB/s |
| Write, level 7 | 31 MB/s | 33 MB/s |

## Measured speed

The times are for an image of 1920×1080 pixels on a shared server with four processors. The image has three colors with 8 bits. For
Group 4 and JBIG, it is black and white.

| Compression | Read | Write |
|---|---|---|
| None | 2 ms | 11 ms |
| PackBits | 2 ms | 13 ms |
| LZW | 13 ms | 20 ms |
| Deflate | 10 ms | 64 ms |
| Zstandard | 9 ms | 52 ms |
| Group 4 | 8 ms | 28 ms |
| JPEG | 15 ms | 17 ms |
| WebP, with loss | 7 ms | 92 ms |
| LERC | 18 ms | 48 ms |
| JBIG | 20 ms | – |

Run the benchmarks with `go test -run '^$' -bench . ./format/tiff/...`.

## Test files

The tests make most files with `internal/ifd`. The directory `testdata` has small synthetic files that libtiff made, for the
compressions and the subsampling that the port does not write.

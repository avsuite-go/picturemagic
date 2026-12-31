# Technical details of `format/miff`

MIFF is the format of ImageMagick. A header has words such as `columns=640`. After the header there are the profiles, the palette and the
samples. A file can have many images.

| File | Contents |
|---|---|
| `header.go` | Reads the header. The table `setters` has one function for each word. |
| `decode.go` | Reads the profiles, the palette and the samples. |
| `compress.go` | Removes the compression. |
| `encode.go` | Writes files. |
| `cache.go` | Reads and writes the format MPC. |

## Samples

A sample has 8, 16, 32 or 64 bits. The reader increases other depths to the next of these values, as ImageMagick does. The writer uses
floating-point samples if the image has more than 8 bits and if a sample is not an integer from 0 to 65535. The setting
`quantum:format` selects the type of the samples: `floating-point` or `unsigned`.

## The format MPC

MPC is for temporary files that a program reads again quickly. It has two files:

- `name.mpc` has the headers, the profiles and the palettes. The first word is `id=MagickPixelCache`. The number `magick-signature` tells
  which version of ImageMagick wrote the file. The reader accepts only the number of the usual 64-bit version with 16 bits and HDRI.
- `name.cache` has the samples as floating-point numbers with 32 bits, as they are in the memory. Each image starts at a multiple of 4096
  bytes.

ImageMagick and the port can read the files of each other. The samples are identical in all bytes. The port reads the full second file into
the memory. ImageMagick maps the file.

## Compression

| Method | Read | Write |
|---|---|---|
| None | yes | yes |
| RLE | yes | yes, but not for floating-point samples |
| Zip, LZW (the two are the same) | yes | yes |
| BZip | yes | no |
| LZMA | no | The writer uses no compression, as ImageMagick does without the library for LZMA. |

The files without a compression and with RLE are identical to those of ImageMagick. The files with Zip have the same samples, but not
the same bytes, because the two compressors are different.

Each row of a compressed file is a part with its length before it. Old files, without a version in the header, have no lengths.

## Differences from ImageMagick

- An image of the port has no place for the montage list, the gravity, the tile offset, the scene number, the border color, the matte color,
  the intensity method and the channel mask. The reader goes past them, and the writer does not write them.
- The reader ignores the times of the file in the properties `date:create`, `date:modify` and `date:timestamp`.
- An image with a palette always has integers as color numbers, also if `quantum:format` is `floating-point`.
- A color number that is too high is an error.
- An image with meta channels, with a palette of more than 65536 colors, or with a palette and the color space CMYK gives
  `format.ErrUnsupported`.

## Measured speed

The times are for a gradient of 1920×1080 pixels with three colors, on a shared server with four processors.

| File | Read | Write |
|---|---|---|
| 8 bits | 3 ms | 7 ms |
| 16 bits | 6 ms | 15 ms |
| 8 bits, RLE | 8 ms | 20 ms |
| 8 bits, Zip | 15 ms | 26 ms |
| MPC, 24 MB | 10 ms | 23 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/miff`.

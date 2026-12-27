# Technical details of `format/webp`

The name is WEBP. The package reads and writes one picture or an animation. It uses the library
`github.com/avsuite-go/imagelibs/webp` for the compression.

## Settings of the writer

The usual quality is 75. A quality of 100 or more selects lossless compression. For a lossless file, a quality of less than 100 permits
small changes of the pixels.

These settings have the value `true` or `false`:

| Setting | Effect |
|---|---|
| `webp:lossless` | Selects lossless compression. This setting has priority over the quality. |
| `webp:exact` | Keeps the colors of transparent pixels. |
| `webp:auto-filter` | Finds the best strength of the filter. |
| `webp:use-sharp-yuv` | Keeps the edges between colors sharp. |
| `webp:emulate-jpeg-size` | Makes a file with approximately the size of a JPEG file. |
| `webp:low-memory` | Uses less memory. |

These settings have a number. The writer gives an error if the number is not in the range:

| Setting | Range | Effect |
|---|---|---|
| `webp:method` | 0 to 6 | The effort. The number 6 gives the smallest file. |
| `webp:target-size` | 0 or more | The size of the file in bytes. |
| `webp:target-psnr` | 0 or more | The signal-to-noise ratio in decibels. |
| `webp:pass` | 1 to 10 | The number of passes. With a target, the usual number is 6. |
| `webp:segments` | 1 to 4 | The number of groups of blocks with a different quality. |
| `webp:sns-strength` | 0 to 100 | How much the quality depends on the contents. |
| `webp:filter-strength` | 0 to 100 | The strength of the filter for the edges of the blocks. |
| `webp:filter-sharpness` | 0 to 7 | The number 0 gives the sharpest result. |
| `webp:filter-type` | 0 or 1 | The number 0 selects the simple filter. |
| `webp:preprocessing` | 0 to 7 | The sum of 1 for equal segments, 2 for noise and 4 for sharp edges between colors. |
| `webp:partitions` | 0 to 3 | The logarithm of the number of partitions. |
| `webp:partition-limit` | 0 to 100 | How much to decrease the first partition. |
| `webp:alpha-quality` | 0 to 100 | The number 100 keeps the alpha values. |
| `webp:alpha-compression` | 0 or more | The number 0 stops the compression of the alpha values. |
| `webp:alpha-filtering` | 0 or more | Selects the filters for the alpha values. |
| `webp:thread-level`, `webp:show-compressed` | 0 or 1 | No effect on the file. |

The setting `webp:image-hint` has no effect on the file. The writer always uses all processors.

## Animations

- The reader gives the first image the size of the animation. Each other image has only its area, with its position in the page.
- The property `webp:mux-blend` tells how to put an image on the images before it.
- The writer of the library accepts only complete pictures of the same size. If the images are different, or if an image shows through the
  next image, the package first makes complete pictures with `layers.Coalesce`.
- A time of less than 10 ms becomes 100 ms. If an image has no time, it gets the time of the image before it.
- If all images are equal, the file has no animation.

## Special behavior

- Some programs write a size in the header that is 12 or 20 bytes too large. The reader corrects it.
- The reader ignores the bytes after the end of the picture.
- The largest width and height are 16383 pixels.
- The file always has 8 bits for each sample, and the color space sRGB.

## Comparison with the C program

The pixels, the metadata and the bytes of the written files are the same as those of the C program with libwebp 1.6.0. The reader accepts
and refuses the same damaged files in the tests. The script `scripts/build-reference.sh` builds this version of the library. It does not
use the SIMD functions.

## Measured speed

The times are for a color picture of 1920×1080 pixels, on a shared server with four processors.

| Compression | Read | Write |
|---|---|---|
| Lossy, quality 75 | 10 ms | 251 ms |
| Lossless | 10 ms | 668 ms |

The library uses most of the time.

Run the benchmarks with `go test -run '^$' -bench . ./format/webp`.

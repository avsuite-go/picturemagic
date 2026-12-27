# Technical details of `dpx`

The package reads and writes DPX, the format of SMPTE 268M. It uses the package `format/internal/film` for the header and the samples,
together with `format/cin`.

## Reader

- A file has up to eight elements. Each element becomes one image.
- The samples have 1 to 32 bits. Samples with 10 or 12 bits can fill a part of a word, or go from one word to the next.
- An element can have gray, RGB, RGBA or YCbCr pixels. In the type 4:2:2, two pixels have the same colors.
- The reader ignores compression, as ImageMagick does.
- An element for printed film or for logarithmic light has the color space `Log`.

## Writer

- The setting `-endian LSB` selects the order of the bytes. A file with this order starts with `XPDS`.
- Images with the depth 10 or 12 have samples that fill a part of a word. All others have no unused bits.
- An image with only grays gets the type for brightness. If the image does not have a gray type, ImageMagick then writes only the first
  part of each row, with all components of its pixels. The port gives the same file. The option `-type truecolor` prevents this.
- The same is true for a YCbCr image with alpha.
- If the size of the image is different from its size in the source file, the writer drops the properties for the place of the image.
- An odd width together with the sampling factor 2 gives `format.ErrUnsupported`.
- The header has the time of the operation. The environment variable `SOURCE_DATE_EPOCH` can give a constant time.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 4 ms | 6 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/dpx`.

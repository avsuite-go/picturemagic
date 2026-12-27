# Technical details of `cin`

The package reads and writes CIN, the format of the film scanner Cineon. It uses the package `format/internal/film` for the header and
the samples, together with `format/dpx`.

## Reader

- The samples have 1 to 64 bits. Three samples with 10 bits fill a word with 32 bits.
- The image has the color space `Log`. A gray image has its samples in red. Green and blue are white, as in ImageMagick.
- The fields of the header become properties. Their names start with `dpx:`, which is the same as for the format DPX.
- ImageMagick does not know most of the simple frame rates, such as 24. The property `dpx:film.frame_rate` is thus not always there.

## Writer

- The writer changes the colors to the color space `Log`, and always writes three components.
- A setting such as `-define dpx:film.format=35` has priority over the property with the same name.
- The header has the time of the operation. The environment variable `SOURCE_DATE_EPOCH` can give a constant time.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 4 ms | 46 ms, with the change to `Log` |

Run the benchmarks with `go test -run '^$' -bench . ./format/cin`.

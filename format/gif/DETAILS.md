# Technical details of `format/gif`

The names are GIF and GIF87. GIF87 writes one image without transparency and without animation. The setting `interlace` writes the
rows in the interlaced order, if its value is not `none`.

## Special behavior

- The reader keeps the images of an animation as they are in the file. It does not put them together. The page, delay, disposal and
  number of repetitions are in the metadata.
- The writer gives each image its own palette. It reduces the colors with the functions of the package `colors`.
- If an image has no control block, it uses the delay and disposal of the image before it. ImageMagick does the same.
- For an interlaced image with 3 or 4 rows, ImageMagick 7.1.2-39 writes incorrect rows. The port writes the correct rows. This is
  the only known difference in the files.

## Compression

The compressor makes the same codes as ImageMagick, thus the files are identical. Only the method to find a sequence is different.
This table has the times to compress 1920×1080 pixels:

| Image | Table of ImageMagick | Direct table | Open addressing |
|---|---|---|---|
| Noise | 24.6 ms | 25.5 ms | 6.3 ms |
| Gradient | 20.1 ms | 19.8 ms | 10.9 ms |
| One color | 9.3 ms | 7.8 ms | 7.3 ms |

The port uses open addressing: if a position in the table is full, the compressor examines the position after it.

## Measured speed

The times are for an image of 1920×1080 pixels that has a palette, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Noise | 26 ms | 21 ms |
| Gradient | 22 ms | 19 ms |

An image without a palette needs approximately 0.3 s more, because the writer reduces the colors first. Run the benchmarks with
`go test -run '^$' -bench . ./format/gif`.

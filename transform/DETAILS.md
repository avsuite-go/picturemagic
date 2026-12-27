# Technical details of `transform`

## Resize

`transform.Resize` calculates the weights for each column and each row one time, and then goes through the image two times. The
order of the two steps and the order of the additions are the same as in ImageMagick, because they have an effect on the rounding.
The rows are independent, so all processors work at the same time. The result does not depend on the number of processors.

Do not merge or sort the weights of `transform.Scale`. Their order and small remainders come from the method of ImageMagick.

## Measured speed

The times are for a color image of 1920×1080 pixels, on a shared server with four processors.

Changes of size, for an image without alpha unless the table shows it:

| Operation | Time |
|---|---|
| Resize to 800×450 | 7.4 ms |
| Resize to 800×450, with an alpha channel | 13 ms |
| Resize to 3840×2160 | 36 ms |
| Scale to 800×450 | 3.1 ms |
| Sample to 800×450 | 0.6 ms |
| Thumbnail of 160×90 | 1.4 ms |

Other operations, for an image with an alpha channel:

| Operation | Time |
|---|---|
| Crop to 1000×1000 | 1.8 ms |
| Flip | 4.5 ms |
| Flop, turn by 90 degrees, trim | 9 to 10 ms |
| Splice | 17 ms |
| Extent, with an alpha channel | 32 ms |

Run the benchmarks with `go test -run '^$' -bench . ./transform`.

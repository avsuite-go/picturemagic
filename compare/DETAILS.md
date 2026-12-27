# Technical details of `compare`

`compare.Measure` calculates the distance between two images with one of 15 metrics. `compare.Highlight` shows the pixels that are
different. The option `-compare` uses the two functions.

A comparison uses the area that the two images have. With `Options.Extend`, it uses the area of the larger image, and the virtual pixels
give the samples that are not there. A channel is part of the comparison if the first image has it and the two images select it. In a gray
image, red, green and blue have the same samples.

| File | Contents |
|---|---|
| `compare.go` | The preparation of the two images |
| `metrics.go` | The metrics that compare samples at the same position |
| `structure.go` | The metrics that use an area or the full image: `SSIM`, `DSSIM`, `PHASE` and `PHASH` |
| `highlight.go` | The image with the differences |

Each metric is a function in one table. Most metrics add values for each row in parallel, and then add the rows in their order. Thus the
result does not depend on the number of processors.

## Results

The distance of two equal images is 0. As in ImageMagick 7.1.2, this is also correct for the metrics that measure how equal the images
are, such as `NCC` and `SSIM`. The port calculates `(1-v)/2` for them. The exception is `PSNR`, which is 1 for equal images.

Some behavior of ImageMagick is not usual, and the port does the same:

- `NCC` and `DPC` do the same calculation.
- For `NCC`, the mean of green and blue is 0 if the second image is gray.
- `PHASH` uses the position of a channel in the first image to select a channel in the other color spaces. For a gray image, only the first
  channel of each color space has an effect.
- `PHASH` uses logarithms of the moments. If an image has a constant channel, the moments show only the rounding errors. Thus
  `statistics.MomentsOf` adds the samples in the order of the C program.

`SSIM` uses a window with the weights of a normal distribution. ImageMagick calculates each window fully. The port calculates the rows
first, and then the columns. For the usual window of 11×11 pixels, this needs 22 multiplications for each value and not 121.

## Differences from ImageMagick

The port has no masks. Thus `compare:masklight-color` has no effect.

## Measured speed

The times are for two color images with 1920×1080 random pixels, on a shared server with four processors. The C program uses one processor.
Its times do not include the time to read the files, but they include the image with the differences.

| Metric | Port | C program |
|---|---|---|
| `RMSE` | 10 ms | 140 ms |
| `NCC` | 26 ms | 460 ms |
| `SSIM` | 130 ms | 1980 ms |
| `PHASE` | 68 ms | 810 ms |
| `PHASH` | 215 ms | 1350 ms |

The image with the differences adds 50 ms to the times of the port.

# Technical details of `compare`

`compare.Measure` calculates the distance between two images with one of 15 metrics. `compare.Highlight` shows the pixels that are
different. `compare.Search` finds a small image in a large image. The option `-compare` uses the first two functions, and the tool
`compare` uses all functions.

A comparison uses the area that the two images have. With `Options.Extend`, it uses the area of the larger image, and the virtual pixels
give the samples that are not there. A channel is part of the comparison if the first image has it and the two images select it. In a gray
image, red, green and blue have the same samples.

| File | Contents |
|---|---|
| `compare.go` | The preparation of the two images |
| `metrics.go` | The metrics that compare samples at the same position |
| `structure.go` | The metrics that use an area or the full image: `SSIM`, `DSSIM`, `PHASE` and `PHASH` |
| `highlight.go` | The image with the differences |
| `search.go` | The search for a small image |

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

## Search

`Search` compares the small image with the large image at each position, and keeps the best position. If two positions are equally good,
the first one is the result. `SearchOptions.Overlap` tells how much of the small image must be in the large image. At the edges, the
virtual pixels replace the samples that are not there. `PHASH` compares only the common area, because it uses the full image.

The rows of the positions are independent, thus the port calculates them in parallel and then examines the values in their order. For the
metrics that use only the differences of samples, such as `RMSE`, the port reads the samples of each image one time and not for each
position.

The time increases with the product of the two areas. ImageMagick has a faster method for some metrics if it has the library FFTW. The
port does not have this method. Use a smaller image to find the approximate position in a large photograph.

With `-similarity-threshold`, the search stops after the first row with a sufficient value. The subsequent rows of the image with the
values are black. In ImageMagick, these rows have random samples.

## Details of the tool

With `-verbose`, the tool `compare` shows the distance of each channel. ImageMagick has two errors here, and the port does the same:

- After a search, the distances are those of the images without an offset.
- The distance of alpha is 0, or 0.5 for `NCC` and similar metrics, if the image does not have four color channels.

## Differences from ImageMagick

- The tool shows its warnings after the result, but not in the same words.
- For `MEPP` with `-verbose`, the information line of the output file does not have the distance.
- ImageMagick reads the selected channels from a MIFF file. The port selects channels only with `-channel`.

## Masks

A metric uses only the pixels that the read masks of the two images accept. Refer to [the details of `raster`](../raster/DETAILS.md).
The setting `compare:masklight-color` is the color of the other pixels in the image with the differences. A search with a read mask is
slower, because it cannot read each image only one time. `PHASH` does not use the mask, as in ImageMagick.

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

The next times are for a search with 160×120 and 32×24 random pixels. They come from the same type of server.

| Metric | Port | C program |
|---|---|---|
| `RMSE` | 60 ms | 260 ms |
| `NCC` | 260 ms | 24900 ms |
| `SSIM` | 1480 ms | 13100 ms |
| `PHASE` | 1210 ms | 5440 ms |
| `PHASH` | 3070 ms | 9730 ms |

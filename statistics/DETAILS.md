# Technical details of `statistics`

`statistics.Of` measures each channel. The first pass gets the range and the sum of the samples. The second pass gets the sums of the
powers of the differences from the mean. The sums of a row do not depend on the number of processors, and thus the result is always
the same. The median uses groups of samples, and sorts only the group that contains it.

`statistics.Histogram` uses a hash table with open addresses. A test with synthetic images of one million pixels gave these times:

| Colors in the image | Map of Go | Hash table |
|---|---|---|
| 512 | 45 ms | 15 ms |
| 32,768 | 105 ms | 22 ms |
| 970,000 | 793 ms | 121 ms |

## Values from adjacent pixels

`statistics.Filter` replaces each sample with a value from a rectangle around it, such as the median. There are three calculations:

- `sums`, for the means and the standard deviation. It adds the samples of each column, and then the sums of the columns.
- `extremes`, for the maximum, the minimum and their difference. It uses the columns in the same way.
- `ranked`, for `Median`, `Mode` and `NonPeak`. It keeps an `order`, which counts equal integers with 16 bits. For each step to the
  right, it adds one column of samples and removes one.

An `order` also has the counts for groups of 64 and 4096 integers, and thus it finds a position quickly. A test with random samples and
one processor gave these times for the median of one sample:

| Size of the rectangle | `order` | Sorted list with changes | New sort for each sample |
|---|---|---|---|
| 3×3 | 49 ns | 110 ns | 84 ns |
| 9×9 | 61 ns | 640 ns | 1970 ns |
| 61×61 | 250 ns | 11,000 ns | not measured |

`statistics.Combine` calculates one image from the pixels at the same position in several images. The median uses all channels of one
pixel. It is the pixel in the middle of the order of the sums of the channels.

Some behavior of ImageMagick is not usual, and `Combine` does the same:

- `RootMeanSquare` does not square the samples of the first image.
- For all operators but the median, an image with fewer channels has an effect only on the first channels of the result.

## Differences from ImageMagick

ImageMagick calculates with 80 bits, and the port calculates with 64 bits. The results agree in 11 digits or more.

`statistics.Depth` reads the samples in their order on one processor. A sample that fits in 2 bits does not always fit in 3 bits, and
thus the result can depend on the order. The port does the same as the C program without OpenMP.

In the result of `Combine`, the channels that are not in the selection are 0. ImageMagick does not write them, and they contain old
memory.

## Measured speed

The times are for a color image with one million pixels and 8 bits, on a shared server with four processors. The times of the C
program do not include the time to read the file.

| Work | Port | C program |
|---|---|---|
| All statistics | 25 ms | 87 ms |
| Depth | 8 ms | 13 ms |
| Number of colors | 130 to 170 ms | 647 ms |
| Signature | 14 ms | 44 ms |

The times of `Filter` for a color image of 1920×1080 pixels. The C program uses one processor.

| Value | Size | Port | C program |
|---|---|---|---|
| Mean | 3×3 | 14 ms | 44 ms |
| Mean | 9×9 | 26 ms | 74 ms |
| Maximum | 9×9 | 40 ms | 100 ms |
| Median | 3×3 | 110 ms | 1480 ms |
| Median | 9×9 | 160 ms | 7800 ms |
| Mode | 9×9 | 200 ms | 8650 ms |

`Combine` with five of these images: 25 ms for the mean, and 51 ms for the median.

## Polynomial

`statistics.Polynomial` adds the powers of the samples of several images. As in the C program, it adds the channels at the same position
in a pixel, and not the channels with the same name. For example, it adds the alpha channel of a gray image to the green
channel of a color image.

## Shape, texture and outline

`statistics.Ellipses` describes the light in a channel with an ellipse and with numbers that do not change if the image turns. `MomentsOf`
gives the values for the perceptual hash.

`statistics.FeaturesOf` counts how frequently two intensities are neighbors. ImageMagick uses a table with one row and one column for
each intensity. For an image with 16 bits, this table can be larger than the memory. The port makes a sorted list of the pairs that are
there. The list is never longer than two times the number of the pixels.

`statistics.Hull` gives the smallest shape without dents around an object. It uses only the first and the last pixel of each row.
`statistics.SmallestBox` tries a rectangle on each side of this shape.

The times are for the full program with the option `-verbose info:` or the format JSON. The images are color images from `plasma:fractal`.

| Work | Image | Port | C program |
|---|---|---|---|
| Moments and hash | 1000×1000, 16 bits | 178 ms | 457 ms |
| Outline | 1000×1000, 16 bits | 68 ms | 223 ms |
| Features | 1000×1000, 8 bits | 207 ms | 1577 ms |
| Features | 100×100, 16 bits | 28 ms | not sufficient memory |
| Features | 1000×1000, 16 bits | 1.6 s | not sufficient memory |

ImageMagick has some rules that are not usual, and the port does the same:

- The maximum correlation coefficient never has a value.
- The probabilities use the number of the pairs that are fully in the image, but the pairs at the edge are also in the sums. Thus the sum
  of the probabilities is larger than 1.

There is one difference. If the color outside of the image needs more channels, ImageMagick adds these channels to the image while it
calculates the features. The port does not change the image.

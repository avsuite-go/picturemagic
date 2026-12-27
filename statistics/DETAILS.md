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

## Moments and textures

`statistics.MomentsOf` calculates the moments of a channel. `Center`, `Ellipse` and `Hu` get their numbers from the moments.

`statistics.FeaturesOf` calculates the texture features of Haralick for four directions. ImageMagick uses a matrix with one value for
each pair of levels, and then examines all values. The size of this matrix is the square of the number of levels. An image with 65,536
levels needs terabytes. The port sorts the pairs of pixels into groups with the same first level, and counts the pairs in each group.
Thus the memory increases only with the number of pixels. The tests used a color image of 1000×1000 pixels with random samples and 4
processors:

| Samples | ImageMagick, full program | Port, full program | `FeaturesOf` |
|---|---|---|---|
| 8 bits | 2.8 s | 0.15 s | 50 ms |
| 16 bits | needs 3.8 TB (calculated) | not measured | 290 ms |

The second correlation measure needs all pairs of levels, because it uses the densities of the two levels. Many levels have the same
density. Thus the function examines each pair of different densities only one time.

Some behavior of ImageMagick is not usual, and `FeaturesOf` does the same:

- Pairs with a pixel outside of the image are in the counts, but not in the divisor. Thus the sum of all parts can be more than 1.
- The sum variance uses the sum entropy, and not the sum average.
- The last sum of two levels has no effect on the sum average, the sum variance and the sum entropy.
- The maximum correlation coefficient is always "nan". ImageMagick can write "-nan".

There is one difference. If the color outside of the image needs more channels, ImageMagick adds these channels to the image while it
calculates the features. The port does not change the image.

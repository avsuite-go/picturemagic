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

## Differences from ImageMagick

ImageMagick calculates with 80 bits, and the port calculates with 64 bits. The results agree in 11 digits or more.

`statistics.Depth` reads the samples in their order on one processor. A sample that fits in 2 bits does not always fit in 3 bits, and
thus the result can depend on the order. The port does the same as the C program without OpenMP.

## Measured speed

The times are for a color image with one million pixels and 8 bits, on a shared server with four processors. The times of the C
program do not include the time to read the file.

| Work | Port | C program |
|---|---|---|
| All statistics | 25 ms | 87 ms |
| Depth | 8 ms | 13 ms |
| Number of colors | 130 to 170 ms | 647 ms |
| Signature | 14 ms | 44 ms |

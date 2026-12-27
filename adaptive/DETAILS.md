# Technical details of `adaptive`

## `Contrast`

`Contrast` is the operation CLAHE of ImageMagick. It has these steps:

1. Convert the image to Lab, and put a border around it, so that all tiles have the same size.
2. Count the pixels of each tile in groups of brightness. This is a histogram.
3. Limit each count, and give the remaining pixels to the other groups. This limits the increase of the contrast.
4. Make a table with the new brightness from each histogram.
5. Calculate each pixel from the tables of the four nearest tiles. Thus the edges of the tiles are not visible.

All tiles, and all areas between them, are independent. `parallel.Tasks` divides them between the processors.

The C program does not stop if the contrast limit is negative. The port uses the smallest limit then. It also gives an error for tiles
that are much larger than the image, because the border needs memory.

An image with 1920 × 1080 pixels needs 230 ms on 4 processors.

## `Threshold`

`Threshold` is the option `-lat`. It moves an area along each row, and it keeps the sum of the samples in the area. In areas with only one
color, the rounding of the sum has an effect on the result. Thus the port adds the samples in the same sequence as the C program.

An image with 1920 × 1080 pixels and an area of 15 × 15 pixels needs 70 ms on 4 processors.

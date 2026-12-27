# Technical details of `adaptive`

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

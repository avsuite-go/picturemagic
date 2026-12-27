# Technical details of `vision`

| Function | Option | Calculation |
| --- | --- | --- |
| `Integral` | `-integral` | Each sample becomes the sum of all samples above it and to the left of it. |
| `Deskew` | `-deskew` | The function finds the angle of the lines of text, and turns the page. |
| `Components` | `-connected-components` | Each area with one color gets a number. |

## Deskew

`Skew` counts the dark pixels in groups of eight pixels. It then calculates the sums along lines with many different angles, which is the
Radon transform. The sums of the rows have the largest differences if the lines of text are horizontal. Each step adds the results of the
step before it. Thus the time increases with the logarithm of the number of angles.

## Components

1. `newLabels` compares each pixel with the adjacent pixels. A "union-find" structure connects the pixels that have almost the same color.
2. `collect` gives each area a number, and calculates its size, position and color.
3. `choose` marks the areas that do not obey the rules in `ComponentOptions`.
4. `merge` gives each marked area the number of the adjacent area with the longest common edge.

Some behavior of ImageMagick is not usual, and the port does the same:

- If the image has an alpha channel, the average alpha value of each area is too large. ImageMagick starts the sum with an incorrect number.
- When the program removes an area, it does not change the size of the adjacent area. A later step can thus miss some pixels.
- The left and right sides of the image touch each other in step 4, and also the top and the bottom.

To add a property of the shape, add a constant and a name for `Metric`, and the calculation in `labels.metric`. The option
`-define connected-components:NAME-threshold` then also operates.

## Speed

These are the times for an image with 1920 × 1080 pixels on 4 processors.

| Function | Time in ms |
| --- | --- |
| `Skew` | 9 |
| `Integral` | 62 |
| `Deskew` | 90 |
| `Components` | 92 |

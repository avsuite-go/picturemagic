# Technical details of `gradient`

`gradient.New` calculates the line or the ellipse for an image from the settings `gradient:...`. The caller adds the stops, and can change
all fields. `Gradient.Paint` paints the gradient over the image. The formats GRADIENT and RADIAL-GRADIENT use these two functions.

`Color` and `Over` are for other packages that put colors on an image. They calculate with 64 bits, as the C program does.

- The bounds have integers, because the C program rounds them before it paints. The line, the center and the radii have 64 bits.
- The pixel at the start of the line gets the offset of the pixel before it. This is a property of ImageMagick, and the port keeps it.
- In a gray image, the gray sample comes from the blue component of the gradient.
- `Paint` returns an error if the bounds are not fully in the image.

The command line of ImageMagick cannot select a spread. `testdata/spread.txt` has the results of a small C program that calls the
function `GradientImage`.

## Measured speed

One million pixels on a cloud computer with 4 processors. The C program used one processor, and its time includes the new image.

| Work | Port | C program |
|---|---|---|
| Linear gradient | 13 ms | 50 ms |
| Radial gradient | 12 ms | 52 ms |
| Clouds (`plasma:`) | 39 ms | 174 ms |

The clouds use one processor, because the order of the random numbers must stay the same.

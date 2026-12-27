# Technical details of `transform`

## Resize

`transform.Resize` calculates the weights for each column and each row one time, and then goes through the image two times. The
order of the two steps and the order of the additions are the same as in ImageMagick, because they have an effect on the rounding.
The rows are independent, so all processors work at the same time. The result does not depend on the number of processors.

Do not merge or sort the weights of `transform.Scale`. Their order and small remainders come from the method of ImageMagick.

If `FilterOptions.Channels` selects only some channels, the others get the sample of the nearest pixel.

## Distort

`transform.Distort` goes through the pixels of the result. For each pixel, a `mapping` calculates the position in the source. To add
a method:

1. Make a type with the methods of `mapping`. If the method can also find the size of the result, add the method of `fitter`.
2. Add a constant, its name, and the function that makes the mapping from the arguments.
3. Add arguments to `distortArguments` in `distort_test.go`.

The color comes from one of two parts:

- `ellipse` calculates a mean with weights. It uses the pixels in an ellipse around the position. This is the usual procedure.
- `interpolator` uses only the nearest pixels. It operates for the filter `Point`, and if the ellipse contains no pixel.

`source` supplies the pixels that are outside of the image. It has one case for each virtual pixel method.

Other packages use `Sampler` to get the color at any position with the same methods.

The number of bits has an effect on the result:

- `equations.go` calculates with 64 bits of precision, because the C program uses the type `long double`.
- `number.SinCos` gives the nearest possible sine and cosine. The functions of the package `math` can have an error in the last bit. Such an
  error can select a different weight.

`transform.Shear` and a rotation of a CMYK image do not convert the background. The C program also uses its components directly.

These results cannot be the same as those of the C program:

- The virtual pixel method `Random`, because the pixels are random.
- A CMYK area with a background that has a gray name, such as `gray50`. Refer to `conform`.

## Colors between points

`transform.SparseColor` makes a gradient from some points. A `field` calculates the colors: `flat` solves equations for a plane,
`nearestPoint` uses one point, and `weightedPoints` uses the average of all points. To add a method, add a type with the method of
`field`, and use it in `newField`.

For 1920×1080 pixels and six points, a method needs between 18 ms (`Bilinear`) and 52 ms (`Inverse`).

For a gray image, the option `-sparse-color` of ImageMagick always needs numbers for green and blue, also if `-channel` does not select
them. `SparseArguments` gives the channels for the numbers.

## Resize that keeps the important parts

`transform.Carve` removes seams or adds pixels to them. A seam is a line with one pixel in each row. The method is from the article "Seam
Carving for Content-Aware Image Resizing" by S. Avidan and A. Shamir (2007).

ImageMagick uses the library `liblqr` for the option `-liquid-rescale`. The port has no code from this library, because its license is
different. Thus the two programs can remove different pixels.

After each seam, `carver.remove` calculates only the costs that can change. To remove 200 columns from an image of 1920×1080 pixels:

| Method | Time |
|---|---|
| Calculate only the costs that can change | 0.8 s |
| Calculate all costs again | 4.6 s |

A change of the height needs twice the time, because the function exchanges the rows and the columns.

## Pixels outside of the image

`NewView` gives the rows of an image for any position, with a method for the positions outside. All goroutines can use the same view.
`View.Window` gives some adjacent rows. If the window moves down, it keeps the rows that it already has. Use it for operations that
calculate a pixel from its neighbors. `View.Image` can have more channels than the original image. Make the result from this image.

## Measured speed

The times are for a color image of 1920×1080 pixels, on a shared server with four processors.

Changes of size, for an image without alpha unless the table shows it:

| Operation | Time |
|---|---|
| Resize to 800×450 | 4.3 ms |
| Resize to 800×450, with an alpha channel | 8.2 ms |
| Resize to 3840×2160 | 32 ms |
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

Operations that calculate the position of each pixel, for an image without alpha:

| Operation | Time |
|---|---|
| Rotate by 20 degrees | 67 ms |
| Distort by 20 degrees, filter `Point` | 33 ms |
| Shear by 20 and 10 degrees | 190 ms |
| Distort to half the size | 170 ms |
| Distort, `Perspective` | 92 ms |
| Distort, `Polar` | 160 ms |
| Distort, `Barrel` | 140 ms |
| Interpolative resize to 800×450 | 5 ms |

Most of the time of a distortion is for the mean in `ellipse.at`. The time increases with the area of the ellipse.

Run the benchmarks with `go test -run '^$' -bench . ./transform`.

# Technical details of `colors`

## Color spaces

`colors.Convert` changes an image to a different color space, and `colors.ConvertColor` changes one color. Both go through sRGB, as
ImageMagick does. A color space is a `model` with two functions, `encode` and `decode`. Models come from smaller parts, such as a
`matrix`, CIE XYZ (`absolute`) or the range 0 to 1 (`unit`). To add a color space, add its functions or data and one line in
`newModel`.

Some behavior of ImageMagick is not usual, and the port does the same:

- OHTA, YCC, Rec601YCbCr, Rec709YCbCr and Log round the samples to 16 bits. The other color spaces do not.
- An image in CMYK does not use linear light, but one color, such as a background, does.
- PGM, PFM and PHM files from CMYK contain the samples of the inks. PPM files contain sRGB.
- `colors.Stretch` and `colors.Threshold` also change the alpha channel.
- The Floyd-Steinberg method of `colors.SetDepth` gives differences only to the next pixel in the row.

The mathematical functions of C and Go do not round in the same way. For HSI, Lab, Luv, LCH, Jzazbz, Oklab, Oklch and Log, the tests
permit a difference of 1 part in 1,000,000. For all other color spaces, the results are identical.

## Color reduction

`colors.Reduce` makes an image with a palette, `colors.ReduceAll` makes one palette for several images, and `colors.Remap` uses the
colors of a different image. The method is the one of ImageMagick: an octree, which has 16 children for each node if there is an
alpha channel. The results are identical to those of the C program for all dither methods.

The result has the channel `raster.Index` with the number of the color, and also the colors themselves. Thus the operations that do
not know palettes work without a change.

## Measured speed

The times are for a color image of 1920×1080 pixels, on a shared server with four processors.

| Color space | From sRGB | To sRGB |
|---|---|---|
| Gray | 5 ms | 7 ms |
| RGB | 29 ms | 31 ms |
| CMYK | 15 ms | 8 ms |
| HSL | 18 ms | 25 ms |
| YCbCr | 8 ms | 9 ms |
| Lab | 93 ms | 38 ms |

A reduction to 256 colors, with the time of the C program for a similar image:

| Dither method | Port | C program |
|---|---|---|
| Riemersma | 290 ms | 290 ms |
| Floyd-Steinberg | 220 ms | 260 ms |
| None | 180 ms | 360 ms |

Run the benchmarks with `go test -run '^$' -bench . ./colors`.

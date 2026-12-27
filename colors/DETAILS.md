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
- The Floyd-Steinberg method of `colors.SetDepth` gives differences only to the next pixel in the row.

The mathematical functions of C and Go do not round in the same way. For HSI, Lab, Luv, LCH, Jzazbz, Oklab, Oklch and Log, the tests
permit a difference of 1 part in 1,000,000. For all other color spaces, the results are identical.

## Color reduction

`colors.Reduce` makes an image with a palette, `colors.ReduceAll` makes one palette for several images, and `colors.Remap` uses the
colors of a different image. The method is the one of ImageMagick: an octree, which has 16 children for each node if there is an
alpha channel. The results are identical to those of the C program for all dither methods.

The result has the channel `raster.Index` with the number of the color, and also the colors themselves. Thus the operations that do
not know palettes work without a change.

`Segment` finds groups of colors from the peaks in the histograms of red, green and blue. A comparison of the peaks at different blur
values removes the noise. The C program gives a pixel outside of all groups to the group with the largest membership (the method
"fuzzy c-means"). This is always the group with the nearest color, thus the port calculates only the distance.

## Operations on values

`colors.Evaluate` and `colors.Apply` calculate each sample with an operator or a function. To add one, add a line to the table
`operators` or `functions`. The files `contrast.go` and `tone.go` have the other operations. They use the same small set of functions:

- `change` applies a function to each sample and to the palette.
- `recolor` applies a function to the three color components together.
- `remap` makes a table from the number of pixels for each brightness.
- `threshold` compares the brightness of a pixel with a limit.

The other files have one group of operations each: `noise.go`, `grayscale.go`, `autothreshold.go` and `decision.go`, which reads files
with ASC CDL color corrections. The file `match.go` has the operations that search for a color, `pattern.go` those that use a pattern or
random limits, and `palette.go` those that move pixels or colors.

The patterns of `OrderedDither` are in `patterns.txt`. To add one, add its limits to this file. The program does not read the file
`thresholds.xml` of the user.

A `raster.Selection` has the channels that an operation changes. The value 0 is the usual selection, and it includes the alpha channel.
With the usual selection, `Stretch`, `AutoLevel`, `AutoGamma` and `Threshold` use one calculation for all channels. With a smaller
selection, each channel gets its own.

Some behavior of ImageMagick is not usual, and the port does the same:

- `LevelColors`, `Modulate`, `Colorize` and `Tint` do not convert the samples or the colors to a different color space.
- `Colorize`, `AutoLevel` and `AutoGamma` find a channel with its position in the pixel. Thus they change alpha only in CMYK images, if
  the selection is not the usual one. `Colorize` does this also for the usual selection.
- `Grayscale` does not convert color spaces such as Lab or CMYK to SRGB.
- `Correct` uses a saturation of 0 if the file has none. The result is then gray.
- `Replace` keeps a gray image gray if its background is gray, also if the new color is not. The result then gets the blue component.
- `Replace` does not convert an RGB color to a space such as HSL, but it converts it to CMYK. `Hide` does no conversion.

`Cluster` divides the image into parts, and the number of parts does not change with the number of processors. Thus the result is the
same on each computer. The rounding of the C program changes with the number of threads.

The operations that use the brightness of a color use the method in `Metadata.Intensity` of the image.

With a seed, `AddNoise` and `RandomThreshold` use one generator for all rows. Thus the result is the same on each computer. It is also the same as that of
the C program with one thread. With more threads, the C program uses the same random numbers for several parts of the image. Without a
seed, each part has its own generator, and all processors do the work.

The tests compare more than 5,000 combinations of images, channels and settings with the C program. They permit a difference of 1 part
in 10,000,000, because the powers and the trigonometric functions of C and Go do not round in the same way.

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

Operations on values:

| Operation | Time |
|---|---|
| Add, level | 24 ms |
| Color matrix | 26 ms |
| Sigmoidal contrast | 32 ms |
| Modulate with HSL | 35 ms |
| Equalize | 59 ms |
| Gamma | 98 ms |
| Replace a color | 26 ms |
| Dither with a pattern | 31 ms |
| Random limits | 38 ms |
| Limits for colors | 38 ms |
| Sort the pixels of each row | 84 ms |
| Segment | 100 ms |

Run the benchmarks with `go test -run '^$' -bench . ./colors`.

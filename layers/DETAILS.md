# Technical details of `layers`

This package changes lists of images that belong together, such as the images of an animation.

## Coalesce

An animation file can store only the part of an image that changes. `Coalesce` makes a full image from each part:

1. Make a canvas with the size of the page and the background color of the first image. The canvas is transparent if the first image
   has an alpha channel.
2. Before each next image, do the disposal of the previous image: keep the pixels, make its area transparent, or go back to the pixels
   before it.
3. Put the image on a copy of the canvas. If the image has an alpha channel, its pixels mix with the canvas.

The property `webp:mux-blend` of an image selects between a mixture and a replacement.

These rules are the same as in ImageMagick:

- The samples do not change to the color space of the first image. If the first image is gray, the results have the red samples of the
  other images.
- If the first image is only partially on the page, its colors are multiplied by its alpha values.

If an image is fully outside of the page, it has no effect. ImageMagick can then clear all pixels of the canvas.

The option `-channel` has no effect on `Coalesce` and `Dispose`. With this option, ImageMagick copies only the selected channels.

## Differences between images

`changes` finds the smallest area with all pixels that are different in two images. It examines the rows at the same time, and goes from
the two sides of a row to the first difference. It does not examine the pixels of a row if the two rows have equal samples. These
functions use it:

| Function | Method of `-layers` | Result |
|---|---|---|
| `Compare` | `CompareAny`, `CompareClear`, `CompareOverlay` | Each image has only the area that changes. |
| `Optimize` | `OptimizeFrame`, `OptimizePlus` | The same, with the disposal that gives the smallest areas. |
| `RemoveDuplicates` | `RemoveDups` | An image that is the same as the next image is gone. |

`Compare`, `Optimize` and the functions that remove images give a list of `Part`. `Part.Source` tells which image of the input a result
comes from.

## Optimize

The input must have full images, for example from `Coalesce`. For each pair of images, the planner calculates the area that changes for
these disposals of the first image, and uses the smallest one:

1. Keep the pixels.
2. Go back to the pixels before the first image.
3. Only with `add`: show the first image a second time, for no time and only in the area that becomes transparent, and then clear this
   area.
4. Make the area of the first image transparent. The area becomes larger if more pixels must become transparent.

A disposal is not correct if a pixel must become transparent and the disposal does not clear it. The planner then uses a different one,
also if its area is larger. With `add`, an image without a change is not in the result, and the image before it stays for a longer time.
As in ImageMagick, an area without pixels has the size of one pixel in this calculation.

`Dispose` gives the pixels that stay after each image. `HideUnchanged` uses the same pixels: it makes a pixel transparent if it is the
same as the pixel behind it. The method `Optimize` of `-layers` does `Coalesce`, `Optimize`, `HideUnchanged` and `colors.ReduceAll`.
The palette has 256 colors, or the number of the last option `-colors`.

## Merge

`Merge` puts all images on one canvas with the background color of the first image. The result always has an alpha channel. Each image
has its own compose method. `Bounds` selects the size of the canvas for `-layers merge`, `-flatten` and `-mosaic`. The settings of the
first image are for all methods.

`Compose` puts one list of images on another list, for `-layers composite`.

## Images side by side

`Append` puts images side by side, down or to the right. `Layer.Gravity` gives the position of an image that is smaller than the
canvas. If the images have different color spaces, the result is SRGB, but the samples do not change to this space.

`Smush` first calculates how far each image can move toward the image before it. It counts the transparent pixels between the two images
in each row or column, and uses the smallest number. If an image does not have this row, the count uses its virtual pixels.

If the space between the images is negative and larger than the images, `Smush` returns an error. The C program then writes an image with
an incorrect size.

## Frames

`AddFrame` fills the frame with its color, draws the two edges with `bevel`, and puts the image in the middle. `AddBorder` is a frame
without edges. As in ImageMagick, the colors do not change to the color space of the image, and a gray image gets the sample of blue.

## Measured speed

`go test ./layers -run '^$' -bench .` for four images with 1920×1080 pixels, on a cloud computer with 4 processors:

| Images | Go | C |
|---|---|---|
| Without alpha | 57 ms | - |
| With alpha | 130 ms | 172 ms |

`Merge` puts three images of this size with alpha on one canvas in 51 ms. ImageMagick does it in approximately 109 ms, with the start of
the program.

The times of the C program in this table do not include its start:

| Operation | Go | C |
|---|---|---|
| `Append` of three images with alpha | 59 ms | 260 ms |
| `Smush` of three images with alpha | 76 ms | 144 ms |
| `AddFrame` | 17 ms | 44 ms |

The next table is for eight images with 1440×1440 pixels and alpha, where some areas change:

| Operation | Go | C |
|---|---|---|
| `Dispose` | 183 ms | 458 ms |
| `Compare` | 145 ms | 1696 ms |
| `Optimize` | 290 ms | 3715 ms |
| `Optimize` with `add` | 430 ms | 7369 ms |
| `HideUnchanged` | 398 ms | 749 ms |
| `RemoveDuplicates` | 38 ms | 1506 ms |

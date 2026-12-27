# Technical details of `composite`

`Apply` puts a source image on a canvas and returns a new image. `Draw` does the same, but it can use the memory of the canvas again.
Use `Draw` to put many images on one canvas.

## Methods

A `blend` has the calculations of one method: the alpha value of the result, the color, and the effect on the area around the source.
To add a method:

1. Add a constant and its name in `method.go`.
2. Add its calculations to the table `blends`. Use one of these functions if possible:
   - `separable` for a function of the two colors. The function does not include the alpha values.
   - `premultiplied` for a function that includes the alpha values.
   - `layer` for a method with a different rule for the alpha of the result.
   - `together` for a method that uses all colors of a pixel at the same time.
3. If the method reads settings, make its calculations in `newBlend`.

The tests use all methods in the list automatically.

`Over`, and `Copy` with the source fully on the canvas, have their own loops, because they are the most frequent methods.

Some methods first calculate a new source image:

- `Blur`, `Displace` and `Distort` get its colors from the canvas. `warp` has a loop for them, and each method has a `reader`.
- `SaliencyBlend` and `SeamlessBlend` repeat a mean of the neighbors until the colors do not change much. Refer to `relaxer`.

`Texture` repeats a small image on a canvas. For most methods, it first makes one source image with all copies, and then calls `Apply`
one time. The formats PATTERN and TILE use it.

## Alpha channel

`SetAlpha` does the changes of the option `-alpha`. Some of them set `Metadata.AlphaMode`, which has an effect on later operations:

| Mode | Set by | Effect |
|---|---|---|
| `AlphaBlend` | all other changes | Alpha is the opacity of the colors. |
| `AlphaUpdate` | `Copy`, `Discrete` | `SetAlpha` operates as if there is no alpha channel in several changes. |
| `AlphaCopy` | `Associate`, `Deactivate` | The same, and operations do not change the alpha values. |

An operation must use `Image.Offsets` or `Image.Changes` to find the channels that it changes. They include the mode.

The write mask of the canvas protects its pixels. `Copy` and `Intensity` do not use the pixels that the read mask of the source hides. Refer
to [the details of `raster`](../raster/DETAILS.md).

These differences from the C program stay:

- `Remove` deletes the alpha channel if the background color is opaque. The C program keeps the channel if the user wrote the color
  with an alpha value, such as `#ff0000ff`.
- `Remove` on a CMYK image can have a difference in the last bit, because the background in inks has 32 bits here and 64 bits there.
- `-rotate` and `-distort` can give different samples for an image in the mode `AlphaCopy`.
- Blur and the operations of the package `morphology` do not use the mode.

## Rules from ImageMagick

- The samples of the source do not change to the color space of the canvas. A gray canvas gets the red samples of the source. A CMYK
  canvas gets no black from an SRGB source.
- `Method.ClipsToSource` tells if a method changes only the area below the source. `Options.Area` replaces this rule.
- In the area around the source, `Options.Channels` has no effect.
- In the area around the source, some methods use the virtual pixels of the source. If both images have an alpha channel, these pixels
  are transparent, but only a CMYK canvas keeps their alpha values.
- `Copy` multiplies the colors by the alpha value if the source is only partially on the canvas.
- Each image can have its own calculation of the brightness, in `Metadata.Intensity`.
- `Modulate` also changes the transparent pixels of the canvas.

The results are the same as those of the C program, bit for bit. The order of the multiplications and additions is important for
this.

## Pairs of images

The file `pairs.go` has two functions that are not methods. The tool `composite` uses them for `-stegano` and `-stereo`.

- `Hide` puts a watermark in the low bits of the samples. The highest bit of the watermark goes to the lowest bit of the image. The next
  bits follow, until all pixels have data.
- `Reveal` reads the watermark. It is the format `STEGANO`. `Hide` and `Reveal` get the position of each bit from `eachPlace`.
- `Anaglyph` joins two images for glasses with one red and one cyan side. The alpha value of the result is the mean of the two images. In
  the C program, this value is calculated but not stored, and the result is transparent.

## Measured speed

`go test ./composite -run '^$' -bench .` for two color images of 1920×1080 pixels, on a shared server with four processors. The times
of the C program are the mean of 8 operations, and include a small part of its start.

| Method | Go | C | Go, with alpha | C, with alpha |
|---|---|---|---|---|
| Over | 13 ms | 28 ms | 17 ms | 37 ms |
| Copy | 8 ms | 17 ms | 9 ms | 22 ms |
| Multiply | 15 ms | 35 ms | 21 ms | 41 ms |
| SoftLight | 36 ms | 110 ms | 44 ms | 116 ms |
| DstIn | 18 ms | 32 ms | 21 ms | 38 ms |
| Dissolve | 17 ms | 33 ms | 21 ms | 41 ms |
| Difference | 24 ms | 48 ms | 28 ms | 54 ms |
| Luminize | 73 ms | 388 ms | 76 ms | 396 ms |
| Blur, with the argument 5 | - | - | 1030 ms | 3220 ms |
| Displace | - | - | 80 ms | 260 ms |
| SeamlessBlend, 20 steps | - | - | 720 ms | 3550 ms |
| SaliencyBlend, 20 steps | - | - | 1130 ms | 4890 ms |

For `SetAlpha`, the time of the C program is the difference between a command line with the option and one without it.

| Change | Go | C |
|---|---|---|
| Off | 13 ms | 16 ms |
| Copy | 21 ms | 46 ms |
| Extract | 28 ms | 65 ms |
| Associate | 15 ms | 41 ms |
| Remove | 28 ms | 41 ms |

Most of the time is in the loop `mix` and in the calls of the calculations. A separate loop for each method is faster, but the code
is then much longer.

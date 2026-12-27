# Technical details of `draw`

| Function | Use |
| --- | --- |
| `Commands` | Does the commands of a text in the language MVG. The option `-draw` and the formats MVG and SVG use this language. |
| `Floodfill` | Gives a new color to an area. It is the option `-floodfill`. |
| `ReadSettings` | Makes the settings of a drawing from the settings of the command line. |

## Structure

- The package `internal/token` divides a text into words and numbers.
- `interpreter` reads the commands. The table `changes` has the commands that change a setting. The table `shapes` has the commands that
  draw something.
- `state` has the settings of one group. The commands `push graphic-context` and `pop graphic-context` use a stack of states.
- `shape` changes curves, circles and paths to lines. It is the only input for the subsequent steps.
- `pen` calculates the outline of a wide line with its corners and ends. The outline is a shape again.
- `scanner` calculates which part of each pixel is in a shape. Edges thus have a mixture of colors.
- `canvas` puts the colors on the image, and applies the clip and the mask.
- `ink` is a color or a pattern.

## Speed of the scanner

ImageMagick compares each pixel with all edges near its row. The port uses a different sequence:

1. For each row, it finds the edges near the row.
2. For each of these edges, it calculates the distance only for the pixels that are near the edge.
3. It counts the edges to the left of each pixel in one pass through the row.

The results are the same. The time for a pixel that is far from all edges does not depend on the number of edges.

These are the times for an image with 1000 × 1000 pixels on 4 processors. The time of ImageMagick does not include the time to read
the image.

| Commands | Port, ms | ImageMagick, ms |
| --- | --- | --- |
| A rectangle | 7 | 42 |
| A circle with a line that has 20 pixels | 14 | 140 |
| A polygon with 100 corners and a line that has 3 pixels | 14 | 560 |
| 100 lines with dashes | 26 | 220 |
| 1000 circles with 18 pixels | 91 | 92 |
| `Floodfill` for all pixels | 31 | 53 |

## Limits

A short text can make a large quantity of work. The port has the same limits as ImageMagick for these conditions, and gives an error:

- More than 400 groups in groups.
- Too many masks, patterns and uses of named groups.
- A pattern or an image that is larger than 2²⁶ pixels and also larger than the canvas.

In addition, a shape can have a maximum of 2²³ points.

## Differences from ImageMagick

The tests compare more than 1500 drawings with ImageMagick. The samples are the same. Only an image that the commands turn or scale can
have a difference in the last bit.

- ImageMagick cannot turn an image by exactly 90 degrees with the command `image`, and gives an error. The port can.
- A shape has a smaller limit for its number of points. ImageMagick permits 2²⁶ points.
- The command `image` gives an error if the caller does not set `Settings.Read`. Thus a drawing cannot read files without permission.
- The name of an image can start only with the formats `data:`, `inline:` and `mpr:`. This is the same as in ImageMagick.
- The command `text` and the function `Annotate` need `Settings.Typesetter`. This package has no fonts. The package
  [fonts](../fonts/DETAILS.md) has a typesetter.
- If a drawing has a clip and a text with a decoration or an outline, the clip stays until the end of the text. ImageMagick removes it after
  the first line.
- After an error, the image has the results of the commands before the error. This is the same as in ImageMagick.

The port keeps these results of ImageMagick, which can be a surprise:

- The end of the command `polyline` has no round end. Its start has one.
- The command `affine` reads the second and the third number in the opposite sequence of the option `-affine`.
- The offsets, the radius and the units of a gradient have no effect. The gradient always fills a full tile.
- In a gray image, a new color from an image or a pattern is the blue component.
- `Floodfill` can also start in the pixel below the start position.

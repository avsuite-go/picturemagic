# Technical details of `format/mvg`

MVG is the drawing language of ImageMagick. A file has the same commands as the option `-draw`. The package [draw](../../draw/DETAILS.md)
does the commands.

## Rules of the reader

- A file name must have the prefix `mvg:`. The extension `.mvg` alone gives an error. This is the same as in ImageMagick.
- The setting `size` gives the size of the image. If it is not there, the first command `viewbox` at the start of a line gives the size.
- The setting `density` changes the size of the image. The value 96 keeps the size.
- The canvas has the color of the setting `background`. The usual color is white.
- Settings such as `fill` and `strokewidth` are the first settings of the drawing.
- The image keeps the text of the drawing. The writer writes this text.

## Safety

- A drawing cannot read other files. The setting `mvg:external-references=true` or `svg:external-references=true` permits them. A rule in
  `policy.xml` for the domain `system`, the name `svg` and the pattern `external-references` can prevent them always.
- An image that is a part of the drawing (`data:`) is always permitted.
- A size from `viewbox` has a maximum of 2²⁶ pixels. The setting `mvg:max-canvas-area` changes this value.
- Files can contain each other in a maximum of 128 levels.

## Interface

| Name | Function |
|---|---|
| `Render` | Makes an image from a text. The reader of SVG uses it. |
| `Reader` | Returns the function that reads the images in a drawing, with the rules in the section "Safety". |
| `Drawing` | Returns the drawing of an image. The setting `mvg:vector-graphics` has priority. |

## Differences from ImageMagick

The command `text` needs `DecodeOptions.Typesetter`. The command line always sets it.

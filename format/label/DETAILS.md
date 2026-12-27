# Technical details of `format/label`

The formats LABEL, CAPTION and TEXT make images from texts. `DecodeOptions.Typesetter` draws the letters, and `DecodeOptions.Expand` replaces
the percent escapes. Without a typesetter, the formats give the error `format.ErrUnsupported`.

## Settings

| Setting | Effect |
|---|---|
| `size` | The size of the image. A side that is 0 or absent gets the size of the text. |
| `pointsize` | The size of the letters. Without it, LABEL and CAPTION calculate the largest size that fits into the image. |
| `label:max-pointsize`, `caption:max-pointsize` | The largest size that the calculation can give. |
| `label:start-pointsize`, `caption:start-pointsize` | The first size of the calculation. |
| `caption:split` | The value `true` also divides words that are too long. |
| `page` | For TEXT, the size of a page and the position of the text, in points. |
| `texture` | For TEXT, the image behind the text. |

The other settings for texts, such as `font`, `gravity` and `fill`, are the same as for the option `-annotate`. As in ImageMagick, the
settings `style`, `stretch`, `weight` and `render` have no effect here.

## Calculation of the size

1. The size of the letters doubles until the text is too large.
2. A binary search finds the size to 0.5 points.

The rules when a text is too large are different for LABEL and CAPTION. The type `rules` has the two differences.

## Differences from ImageMagick

The tests compare 400 random texts with ImageMagick. The samples are the same. The escapes `%f`, `%i` and `%m` in the text of LABEL and
CAPTION give no text.

## Measured speed

A caption with 360 letters on 1000 × 500 pixels needs 17 ms on a computer with 4 processors. ImageMagick needs 290 ms.

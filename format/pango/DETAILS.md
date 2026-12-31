# Texts with markup

The format PANGO makes an image from a text such as `pango:'<b>bold</b> and <span color="red">red</span>'`. ImageMagick uses the library Pango for
this work. This package is a port of the reader, with its own code for the markup and for the layout. The fonts are those of the other
texts of PictureMagic.

## Files

| File | Contents |
| --- | --- |
| `pango.go` | The settings, the size of the image, and the commands that draw the text |
| `markup.go` | The markup: elements, attributes, sizes, colors and font names |
| `layout.go` | The rows: line ends, tabulators, justified rows and the ellipsis |

The package writes the commands of the language MVG, and the package `draw` does them.

## Markup

- The elements are `b`, `big`, `i`, `s`, `small`, `span`, `sub`, `sup`, `tt` and `u`.
- `span` has the attributes for the font, the size, the thickness, the colors, the lines, the position and the distance of the letters.
- These attributes have no effect: `variant`, `font_features`, `lang`, `fallback`, `gravity`, `gravity_hint`, `show`, `insert_hyphens`,
  `allow_breaks`, `line_height`, `text_transform` and `segment`.
- A text that is not correct markup becomes a usual text, as in ImageMagick.

## Settings

| Setting | Effect |
| --- | --- |
| `size` | The size of the image. Without it, the image has the size of the text. |
| `page` | The margins, such as `+10+5` |
| `pango:align` | `left`, `center` or `right` |
| `pango:ellipsize` | The position of the ellipsis: `start`, `middle`, `end` or `none` |
| `pango:hinting` | `none` or `full` |
| `pango:indent` | The indentation of the first row in pixels. A negative value is for the other rows. |
| `pango:justify` | `true` makes the rows equally wide |
| `pango:markup` | `false` keeps the markup as text |
| `pango:single-paragraph` | `true` ignores line ends |
| `pango:wrap` | `word`, `char` or `word-char` |

The settings `density`, `font`, `pointsize`, `fill`, `background`, `gravity`, `direction` and `interline-spacing` also have an effect.

## Differences from ImageMagick

- The width of a text can be different by some pixels, because Pango does not round the positions in the same way.
- There is no shaping. Thus Arabic and Indic texts are not correct, and there is no text from right to left or from top to bottom.
- A letter that is not in the font is a space. Pango uses a different font.
- If there is no slanted font, the letters are upright. Pango makes slanted letters from the upright font.
- A line that ends in a word has no hyphen.
- The settings `pango:auto-dir`, `pango:gravity-hint` and `pango:language` have no effect.
- If the user selects no font, PictureMagic uses a font without serifs. Pango asks the program Fontconfig.

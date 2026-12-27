# Technical details of `fonts`

The package finds the fonts of the computer and draws the letters. The engine is the module `freetype` in the repository `imagelibs`, which
is a port of FreeType 2.14.3. The package [draw](../draw/DETAILS.md) calculates the positions of the lines, and puts the letters on the
image.

## Selection of a font

1. A setting `font` that starts with `@`, or that is the name of a file, selects this file. A number in square brackets after the name
   selects one font of a collection, such as `@fonts.ttc[1]`.
2. Then the package compares the setting `font` with the names in the catalog.
3. Then it uses the family, the style, the width and the thickness of the text. `Catalog.Family` gives points to each font of the family.
4. If there is no result, it uses the family Arial or Helvetica, and then the first font in alphabetical order.

The catalog has the fonts from these sources. If two fonts have the same name, the last one has priority.

- The files `type.xml` in the directories of the [policy file](../policy/DETAILS.md).
- The file `type.xml` in the directory of the environment variable `MAGICK_FONT_PATH`.
- The font directories of the operating system.

ImageMagick uses the library Fontconfig for the fonts of the system. The port reads the names from the font files. It reads only the tables
that have the names, and thus 119 files need 2 ms. The names, the families, the styles and the thicknesses are the same as those of
Fontconfig for the test computer.

## Drawing of the letters

`Typesetter` implements the interface `draw.Typesetter`. It keeps eight fonts open, and the sizes of the letters that it measured. Do not
use it in two goroutines at the same time.

Each character gives one glyph. The kerning is from the table `kern` of the font.

## Safety

The function `Typesetter.Read` reads the files. The command line uses `Session.ReadData`, and thus the rules for paths are also applicable
to fonts. The rule `font` for the domain `system` gives one font file for all texts that do not give a file.

## Differences from ImageMagick

The tests compare 400 random texts and 512 selections of a font with ImageMagick. The samples are the same.

- The port has no shaping. ImageMagick has it only with the library Raqm. Thus Arabic and Indic text, and ligatures, are not correct.
- A picture of a letter with gray levels in a font file has the correct position. ImageMagick puts all of these pictures at the start of the
  text.
- The package shows a message one time, although a text has several lines.

## Measured speed

These are the times on a computer with 4 processors. The time of ImageMagick does not include the time to start and to make the image.

| Work | Port, ms | ImageMagick, ms |
| --- | --- | --- |
| 1000 letters with 24 points on an image with 1000 × 1000 pixels | 12 | 28 |
| The same letters with an outline | 63 | 200 |

`go test ./fonts -run '^$' -bench .` measures them again.

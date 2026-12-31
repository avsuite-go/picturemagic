# PostScript reader

ImageMagick uses the program Ghostscript to read PostScript files. This package does it in Go, without other programs. It reads PS, EPS,
EPSF, EPSI, EPI, EPT, EPT2 and EPT3.

## How it operates

1. `comments.go` reads the comments at the start of the file: the size, the resolution and the profiles.
2. `internal/postscript` executes the program. It is an interpreter for the levels 1 to 3 of the language.
3. `internal/postscript/draw` has the operators that draw. They write a PDF document in the memory.
4. `internal/pages` draws the pages of this document. The [PDF reader](../pdf/DETAILS.md) uses the same package and library.

## Structure of the interpreter

| File | Function |
| --- | --- |
| `interpreter.go` | The stacks, the execution and the interface for other packages. |
| `file.go`, `filter.go`, `lzw.go` | The files and the filters for compressed data. |
| `operators_*.go` | The operators of the language. |
| `draw/painter.go`, `draw/operators.go` | The graphics state and its operators. |
| `draw/canvas.go` | Writes the commands for a page. The package `internal/pdffile` writes the PDF document. |
| `draw/color.go`, `draw/pattern.go`, `draw/image.go` | Color spaces, patterns, shadings and pictures. |
| `draw/font.go`, `draw/face.go`, `draw/text.go`, `draw/cid.go` | Fonts and text. |

A new package can add operators. Refer to the function `Use` of the interpreter.

## Limits for unknown files

A program cannot read or write files, and it cannot start other programs. The interpreter counts the steps and the memory, and it stops
at the limits in `draw.Limits`.

## Fonts

A program can contain its own fonts. For all others, the reader uses the free fonts Arimo, Tinos, Cousine and DejaVu Sans. The letters
get the widths of the usual PostScript fonts.

## Settings

| Setting | Effect |
| --- | --- |
| `density` | The number of pixels in an inch. The usual value is 72. |
| `page` | The size of the image. |
| `eps:use-cropbox` | If it is false, an EPS file has the size of a page and not the size of its drawing. |

The reader draws only the pages that the user selects, such as `file.ps[2]`.

## Tests

The comparison with Ghostscript 10.02.1 used 170 programs: files that Poppler and Ghostscript made from the sample files of the PDF
reader, and the samples of Ghostscript. Only one program does not draw, and it also stops in Ghostscript.

## Differences from ImageMagick

- The pixels at the edges of shapes and letters are different, because a different program draws them.
- The image always has the color space sRGB. ImageMagick gives a CMYK image if the file contains CMYK colors.
- The setting `eps:fit-page` has no effect.
- Transfer functions, halftones and overprint have no effect.
- Vertical text and multiple master fonts are not available. For CID fonts, only the map `Identity` is built in.
- A picture with fewer pixels than its area on the page has sharp steps, also if the file asks for an interpolation.

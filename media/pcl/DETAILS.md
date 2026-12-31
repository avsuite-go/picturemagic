# PCL reader

ImageMagick uses the program GhostPCL to read files for printers. This package does it in Go, without other programs. It reads files in the
languages PCL 5, HP-GL/2 and PCL XL (PCL 6). The package [format/pcl](../../format/pcl/DETAILS.md) of the main module has the writer.

## How it operates

1. `internal/pcl` divides the file into jobs. The commands of the Printer Job Language (PJL) select the language of a job.
2. `internal/pcl` changes each page to a page of a PDF document in the memory.
3. `internal/pages` draws the pages. The [PDF reader](../pdf/DETAILS.md) uses the same package and library.

| File in `internal/pcl` | Function |
| --- | --- |
| `document.go` | Divides the file, and writes areas and pictures to the PDF document. All languages use it. |
| `mosaic.go` | Collects thin rectangles that touch each other, and draws them as one picture. |
| `printer.go` | Reads the commands of PCL 5. It also has the macros. |
| `page.go` | Paper, margins, directions and the cursor. |
| `drawing.go`, `palette.go` | Patterns, rectangles, operations and colors. |
| `raster.go`, `unpack.go` | Pictures and the methods that compress them. |
| `text.go`, `fonts.go`, `symbols.go` | Text, the selection of a font and the symbol sets. |
| `softfont.go` | Fonts in the file, with dots or in the format TrueType. |
| `plotter.go`, `plotter_commands.go` | The language HP-GL/2. |
| `xl.go`, `xl_*.go` | The language PCL XL. |

## Fonts

A printer has its own fonts, and the file has only their names. The package uses the free fonts of the package `internal/typeface` in their
place. For Courier, Letter Gothic and Line Printer it makes the letters narrower or wider, so that the columns agree.

## Settings

| Setting | Effect |
| --- | --- |
| `density` | The number of pixels in an inch. The usual value is 72. |

The reader draws only the pages that the user selects, such as `file.pcl[2]`.

## Limits for unknown files

There are limits for the number of pages, macros in macros, the size of the drawing commands, and the data that the package reads again.

## Tests

There was no GhostPCL for a comparison. Ghostscript made 21 files in the language PCL XL and some files in the language PCL 5 from PDF files.
The pages were compared with the pages that Ghostscript draws from the PDF files. A test reads the files of our writer, and all pixels are
the same. Other tests examine each group of commands on small pages.

## Differences from ImageMagick

- The image has the size of the paper. ImageMagick asks for the size of US Letter for each page.
- The setting `page` has no effect.
- Of the 256 raster operations, only those that paint, hide or leave the page have an effect. Operations that change the colors of the page,
  such as XOR, paint as usual.
- The fonts in the format Intellifont, symbol sets in the file, and vertical text are not available.
- A palette in the color spaces L\*a\*b\* or YCbCr has the colors of an RGB palette.

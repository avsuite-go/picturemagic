# XPS reader

ImageMagick uses the program GhostXPS to read XPS files. This package does it in Go, without other programs. It also reads OpenXPS files.

## How it operates

1. `internal/xps/archive.go` reads the ZIP file and finds the pages.
2. `internal/xps` changes each page to a page of a PDF document in the memory.
3. `internal/pages` draws the pages. The [PDF reader](../pdf/DETAILS.md) uses the same package and library.

| File in `internal/xps` | Function |
| --- | --- |
| `markup.go` | Reads the XML text in UTF-8 or UTF-16. |
| `page.go` | Draws pages, canvases and paths. |
| `geometry.go` | Reads paths in the short notation and as elements. |
| `brush.go` | Draws colors, gradients, pictures and patterns. |
| `glyphs.go` | Draws text with the fonts in the file, also if their first bytes are hidden. |

The letters are areas in the PDF document. Thus all brushes and the simulated bold and italic styles operate in the same way as for paths.

## Settings

| Setting | Effect |
| --- | --- |
| `density` | The number of pixels in an inch. The usual value is 72. |

The reader draws only the pages that the user selects, such as `file.xps[2]`.

## Limits for unknown files

A brush can contain not more than 50 brushes. There are also limits for the size of the parts, the drawing commands and the pictures.

## Tests

There was no GhostXPS for a comparison. 38 files that Ghostscript made from PDF files, and one file with all types of brushes and text,
were compared with MuPDF.

## Differences from ImageMagick

- The image has the size of the page. ImageMagick asks for the size of US Letter for each page.
- The settings `page`, `xps:fit-page` and `xps:use-cropbox` have no effect.
- The color profiles of pictures and of the notation `ContextColor` have no effect.
- A line has the same cap at its two ends. The triangle cap is round.
- Pictures in the format JPEG XR are not available.

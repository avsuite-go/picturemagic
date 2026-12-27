# Technical details of `format/svg`

## Names

| Name | Read | Write | Contents |
|---|---|---|---|
| SVG | yes | yes | An XML text |
| SVGZ | yes | yes | An XML text with the compression GZIP |
| MSVG | yes | yes | The same as SVG |
| RSVG | yes | yes | The same as SVG |

The reader is a port of the internal reader of ImageMagick. It does not use the library librsvg. Thus the reader has the limits of the
internal reader: filters, animations and CSS selectors with more than one part have no effect.

## Sequence of the reader

1. `expand` decompresses the file.
2. `parse` reads the XML text. It calls a `handler` for each part of the text.
3. `converter` is the handler. It changes each element to commands of the language MVG.
4. `mvg.Render` makes the image. All rules of the package [mvg](../mvg/DETAILS.md) are applicable, also those for other files.

## Sequence of the writer

- For an image with a drawing, `writeDrawing` changes the commands to elements. In MVG, a setting can be after a shape. In SVG, a setting
  is only at the start of an element. Thus the writer opens an element `g` for such settings.
- For an image without a drawing, the file contains the pixels as a PNG image.
- The setting `svg` replaces the contents of the file.

## Limits

- The elements have a maximum of 600 levels.
- A file has a maximum size of 2²⁸ bytes after decompression.
- The names for texts (`<!ENTITY>`) can add a maximum of 2²⁴ characters.
- The setting `svg:max-text-glyphs` gives the largest number of characters in the texts.
- The character sets are UTF-8, UTF-16, ISO-8859-1 and Windows-1252.

## Differences from ImageMagick

A comparison used 4737 SVG files from different programs. The commands were the same for all of them. The pixels, with 8 bits, were the same
for all files but one. That file has two gradients with the names `e` and `E`, and ImageMagick uses the incorrect one.

- The writer of ImageMagick stops at an unknown command and gives an incomplete file. The port gives an error.
- The writer of ImageMagick puts settings outside of a group into the text of the file, where they have no effect. The port writes a group.
- The format SVGZ always has compression. ImageMagick writes `svgz:-` without compression.
- The names from `<!ENTITY>` also have an effect in attributes. In ImageMagick, they have an effect only in texts.
- A drawing with a text needs `DecodeOptions.Typesetter`. The command line always sets it.

## Tests

The usual C program for the tests cannot read XML. Thus the files `testdata/*.mvg` have the commands that ImageMagick 7.1.2-39 with
libxml2 makes from the SVG files. The tests compare the commands with these files, and the pixels with the C program.

## Measured speed

The times are for a file of 1 MB with 10,000 groups and paths, on a shared server with four processors.

| Work | Time |
|---|---|
| Change the file to commands | 53 ms |
| Change the commands to a file | 31 ms |
| Read the file and make an image of 1000 × 1000 pixels | 0.17 s |
| The same with ImageMagick | 0.16 s |

Run the benchmarks with `go test -run '^$' -bench . ./format/svg`.

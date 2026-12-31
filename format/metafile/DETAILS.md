# Reader for Windows drawings

This package reads the formats WMF, WMZ and EMF. A file is a list of calls to the drawing functions of Windows. The package changes them to a
drawing in the language [MVG](../mvg/DETAILS.md), and then the package `mvg` makes the image. The image keeps the drawing. Thus you can write
it to an SVG or MVG file without a loss.

ImageMagick reads WMF with the library `libwmf`, and it reads EMF only on Windows. This package needs no library, and it reads all formats on
all systems.

## Structure

| File | Contents |
| --- | --- |
| `metafile.go` | The formats, the fields of a record and the table of the objects |
| `wmf.go`, `emf.go` | A function for each record of the two formats |
| `player.go` | The shapes, pens, brushes and clips. The two formats use the same functions. |
| `objects.go` | Pens, brushes, fonts, palettes and the settings that a file can save |
| `mapping.go` | The change from positions in the file to positions on the page |
| `outline.go` | Lines, curves and the calculation of clips |
| `text.go` | Texts and the similar fonts for a computer without the fonts of Windows |
| `bitmap.go` | Bitmaps and raster operations |

## Settings

| Setting | Effect |
| --- | --- |
| `density` | The number of pixels in an inch. The usual value is 72. |
| `size` | The size of the image in pixels, only for EMF |
| `background` | The color of the page. The usual color is white. |

## Size

- The size of a WMF file is in its additional header. If there is no such header, the size is that of the window. The unit is then 1/72 inch for
  a small window, and 1/1440 inch for a large one.
- As in ImageMagick, the shapes of a WMF file always fill the image. The margins of the page are not in the image.
- An EMF file has a frame, and the image is this frame.

## Differences from ImageMagick

- Texts have the size that Windows gives them. In ImageMagick, they are smaller.
- Letters can have the positions, the width and the character set that the file gives.
- If a font is not on the computer, the package uses a font with similar letters.

## Limits

- Files that contain only records of the newer format EMF+ give an error. Files with the two types of records are possible.
- A raster operation is possible if it copies, inverts, multiplies (`SRCAND`), adds (`SRCPAINT`) or exchanges (`SRCINVERT`) a bitmap, or if it
  fills an area. Other raster operations have no effect.
- Shapes replace the colors below them. The binary operations that mix the colors have no effect.
- A triangle with three colors gets the mean color.
- The functions `FloodFill`, `FrameRegion`, `PlgBlt` and `WidenPath` have no effect.
- The character sets for Chinese, Japanese and Korean are only possible in EMF files, because their texts are in Unicode.
- Old bitmaps for a device must have 1, 24 or 32 bits for each pixel.

## Tests

The tests make files with one or more records, and examine the colors of the pixels. The 19 example files of `libwmf` and ImageMagick were
compared with ImageMagick 6.9.12 and `libwmf` 0.2.13. The sizes are the same if the size does not depend on a text. Refer to the
[ledger](../../internal/ledger/states/other.csv) for the state.

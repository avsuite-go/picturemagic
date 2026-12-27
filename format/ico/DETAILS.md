# Technical details of `format/ico`

The names are ICO, CUR, ICON and ICN. All have the same reader and writer. Only ICO writes more than one image in a file. The largest
size is 512×512 pixels.

## Settings

| Setting | Effect |
|---|---|
| `icon:auto-resize` | Makes several sizes from the first image, such as `64,32,16`. |
| `icon:png-compression-size` | The smallest size for which the writer uses PNG. |

## Special behavior

- An image can be a PNG file. The reader and the writer use the package `format/png` if the program
  registers it. If not, they return `format.ErrUnsupported`. The
  writer uses PNG for images with more than 256 rows and columns. To prevent this, select no compression.
- CUR files get the type number of an icon, and the position of the pointer is lost. ImageMagick does the same.
- The reader refuses an icon of Windows 1 that is too short. ImageMagick gives an image with incorrect pixels.

## Measured speed

The times are for an icon of 256×256 pixels, on a shared server with four processors.

| Bits of a pixel | Read | Write |
|---|---|---|
| 8 | 0.44 ms | not measured |
| 32 | 0.34 ms | 0.53 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/ico`.

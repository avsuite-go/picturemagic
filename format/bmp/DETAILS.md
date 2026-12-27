# Technical details of `format/bmp`

The names are BMP, BMP2, BMP3, DIB and ICODIB. DIB is a file without the first 14 bytes. ICODIB is a DIB with a transparency mask, as in
an icon, and has only a reader.

## Settings

| Setting | Effect |
|---|---|
| `bmp:format` | Selects the version of the header: `bmp2`, `bmp3` or `bmp4`. |
| `bmp:subtype` | Selects the layout of 16-bit pixels: `RGB565`, `RGB555`, `ARGB4444` or `ARGB1555`. |
| `bmp3:alpha` | Writes the alpha channel in version 3. |
| `bmp:ignore-filesize` | Accepts a file with an incorrect size in its header. |
| `depth` | The value 16 selects 16-bit pixels for DIB. |
| `size` | Reads only a part of a DIB. |

## Special behavior

- A pixel with a color number that is too high is an error. If a pixel has one bit, the reader uses the color 0. ImageMagick does the same.
- The reader refuses two files that are one after the other, because the size in the first header is not correct. The writer can make
  such a file. ImageMagick does the same.
- A BMP file can contain a JPEG or PNG image. The reader uses the registered package for this format, or returns
  `format.ErrUnsupported`. A DIB file cannot contain them. ImageMagick does the same.
- ImageMagick also synchronizes the resolution and other metadata with the profiles of Photoshop. The port does not do this yet.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Bits of a pixel | Read | Write |
|---|---|---|
| 8 | 8 ms | 9 ms |
| 16 | 27 ms | not measured |
| 24 | 5 ms | 13 ms |
| 32 | 6 ms | 15 ms |

Files with 32 bits and the usual masks do not use the general function for masks. This made them four times faster.

Run the benchmarks with `go test -run '^$' -bench . ./format/bmp`.

# Technical details of `tga`

The package reads and writes TGA, ICB, VDA and VST. The four names have the same files.

## Reader

- The reader accepts files with a palette, colors or grays, with and without compression, in all four directions.
- A color can have 15, 16, 24 or 32 bits. An image with 15 or 16 bits has the depth 5. A gray image with 16 bits has different
  samples for red and blue, as in ImageMagick.
- The setting `tga:preserve-orientation` keeps the order of the rows and pixels. The orientation then tells the order.
- The data at the end of the file can have the properties `tga:author`, `tga:comment` and `tga:software`. They can also tell that the
  image has no alpha.
- A palette image with 24 or 32 bits for each pixel gives `format.ErrUnsupported`.

## Writer

- An image without alpha that has only grays becomes a gray image. The option `-type` can prevent this.
- An image with not more than 256 colors in its palette becomes a palette image.
- `-depth 5` selects 16 bits for each pixel.
- `-compress RLE` compares the samples, and not the bytes. Thus two pixels with equal bytes can be in different runs.
- The setting `tga:write-footer` adds the text at the end of the file.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 9 ms | 14 ms |
| Color, compressed | 11 ms | 30 ms |
| Palette | 10 ms | 3 ms |
| Palette, compressed | 12 ms | 16 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/tga`.

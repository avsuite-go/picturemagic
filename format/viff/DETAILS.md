# Technical details of `viff`

The package reads and writes VIFF and XV, the files of the program Khoros. The two names have the same files.

## Reader

- An image has one to four planes of samples, or a palette with one plane of color numbers.
- The samples can be bits, integers with 8, 16 or 32 bits, or floating-point numbers.
- For samples with more than 8 bits, ImageMagick limits the result to 255 after it changes the range to 16 bits. Thus almost all pixels
  become white. The port gives the same result.

## Writer

- An image without a palette has three planes, or four planes with alpha.
- A gray image with a palette has bytes from the range of 16 bits, with 255 as the limit. Thus many pixels are white in the file. This is
  also the result of ImageMagick.
- An image with a palette of two grays has one bit for each pixel.

## Measured speed

The times are for an image of 1920×1080 pixels, on a shared server with four processors.

| Image | Read | Write |
|---|---|---|
| Color | 11 ms | 22 ms |
| Palette | 10 ms | 3 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/viff`.

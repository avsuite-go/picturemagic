# Reader for DJVU

This package reads the pages of DJVU files, which are usually scanned books. ImageMagick uses the library DjVuLibre. PictureMagic uses the package
`internal/djvu`, which is a changed copy of [go-djvu](https://github.com/obulat/go-djvu) 0.1.0 (MIT license). Its author wrote it from the
specification, and not from the source code of DjVuLibre, which has the GPL license.

## Pages

- A file can have one page or many pages. Files whose pages are in other files are not supported. ImageMagick also cannot read them.
- A page with only a black layer becomes an image with a palette of two colors. The color space of the other pages is `RGB`, as in ImageMagick.
- At the size of the page, the pixels are the same as in ImageMagick, except for JPEG layers. There the mean difference is 0.2 %.
- With the setting `density`, the image gets a different size. Its pixels are not the same as in ImageMagick, but the difference is small.

| Page | Difference with other sizes (root of the mean square) |
| --- | --- |
| Photograph | 0.2 % to 1.2 % |
| Drawing with a palette | 0.2 % to 1.7 % |
| Black and white | 0 % to 4 % |

## Changes to go-djvu

- A damaged file of some bytes could ask for thousands of large symbols. Now there is a limit for the work.
- The size of a layer must agree with the size of the page. Thus the limits of PictureMagic also apply to the layers.
- A panic in a goroutine becomes an error.
- JPEG layers are possible.
- Symbols decode faster.
- The functions for texts, notes, bookmarks and for the writer are not in the copy.

## Speed

The time to read a page of 2550 x 3300 pixels, with four processor cores:

| Page | PictureMagic | ImageMagick |
| --- | --- | --- |
| Black text | 0.15 s | 0.14 s |
| Photograph | 0.79 s | 0.27 s |

## Limits

Layers with the compression MMR (`Smmr`) and with JPEG 2000 (`BG2k` and `FG2k`) are not supported. Usual programs do not write them.

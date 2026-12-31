# PDF reader

ImageMagick uses the program Ghostscript to read PDF files. This package uses the Go library [go-pdfkit](https://github.com/go-pdfkit/render).

## Selection of the library

The test used the first page of 333 sample files from the source packages of pikepdf, PyMuPDF, pypdf and OCRmyPDF. It compared each page
with the result of Ghostscript 10.02.1 at 72 dots per inch. A page is near if its mean difference is not much larger than that of MuPDF or
Poppler (1.5 times this difference, plus 0.5 of 255 levels).

| Library | Near pages | Usual time for a page | Lines of code |
| --- | --- | --- | --- |
| go-pdfkit/render 0.72.1 | 319 | 37 ms | 11 000, and its packages |
| Aspose.PDF FOSS for Go 0.20.3 | 325 | 154 ms | 134 000 |

## Corrections before the drawing

`internal/pages/pictures.go` changes some pictures of a page before the library draws it, and restores them after it:

- A picture that is smaller than its mask gets the size of the mask. The library uses only one sample of the mask for each pixel of the
  picture. Scanned documents often have a picture with one pixel and a large mask with the letters.
- `internal/samples` decompresses JPEG 2000 pictures that have a color space in the document, because the library ignores this color
  space.

## Transparent pages

The library makes all pixels of a picture opaque if the page is transparent. Thus the package `internal/pages` draws a page with pictures
two times: on black and on white. It calculates the alpha values from the difference. It draws all other pages only one time.

## Settings

| Setting | Effect |
| --- | --- |
| `density` | The number of pixels in an inch. The usual value is 72. |
| `authenticate` | The password. |
| `pdf:use-cropbox`, `pdf:use-trimbox` | The image has the size of a different rectangle of the page. Usually, it has the size of the media box. |
| `pdf:hide-annotations` | The image does not have notes and form fields. |

The reader draws only the pages that the user selects, such as `file.pdf[2]`.

## Differences from ImageMagick

- The pixels at the edges of shapes and letters are different, because a different program draws them.
- The image always has the color space sRGB. ImageMagick gives a CMYK image if the file contains CMYK colors.
- The settings `page`, `pdf:fit-page`, `pdf:printed` and `pdf:interpolate` have no effect.
- The names of special inks and the XMP profile are not in the image.
- If a picture has more pixels than its area on the page, each pixel of the image shows only one of them. Ghostscript calculates their
  average if the file asks for an interpolation.
- Letters cannot be a clipping area (the text rendering modes 4 to 7). The full picture behind the letters is visible.
- A page that needs more than 30 seconds is an error.

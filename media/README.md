# PictureMagic with more formats

This directory has a second version of the PictureMagic program. It also reads the pictures of current telephones and websites, the raw photos of digital cameras, and the pages of PDF, PostScript, XPS and PCL documents. It writes HEIC and AVIF files.

## What it can do

- **HEIC and HEIF**, the format of photographs from iPhones and many other cameras.
- **AVIF**, a format of websites with very small files.
- **AVCI**, an older format of some cameras.
- **Camera RAW**, the original photos of digital cameras from Canon, Nikon, Sony, Fujifilm, Panasonic, Olympus and many other makers. DNG files are also possible.
- **PDF** and Adobe Illustrator documents. Each page becomes a picture.
- **XPS** documents from Windows.
- **PCL** files, which programs send to laser printers.
- **PostScript** and **EPS** documents. You do not need Ghostscript.

It also reads animations and transparent pictures in the first two formats.

It writes HEIC, HEIF and AVIF. It cannot write AVCI.

## Try it

Download a file with `heic` in its name from the [nightly release](https://github.com/avsuite-go/picturemagic/releases/tag/nightly), and unpack it. There are files for Linux, Windows and macOS.

Or install [Go](https://go.dev/dl) 1.27 or later, and then install the command:

```
GOEXPERIMENT=simd go install github.com/avsuite-go/picturemagic/media/cmd/picmagic@latest
```

The setting `GOEXPERIMENT=simd` makes the program faster. In PowerShell, use `$env:GOEXPERIMENT = "simd"` before `go install`.

Change a photograph to JPEG:

```
picmagic photo.heic photo.jpg
```

Make a small HEIC file from a JPEG photograph:

```
picmagic photo.jpg -quality 60 photo.heic
```

Make a small AVIF file for a website:

```
picmagic photo.jpg -quality 60 photo.avif
```

Change a raw photo of a camera to JPEG:

```
picmagic photo.nef photo.jpg
```

Change the first page of a document to a picture with 150 dots per inch:

```
picmagic -density 150 "document.pdf[0]" page.png
```

## Why this is separate

HEIC, AVIF and AVCI use the decoders of [ffmpeg-go](https://github.com/avsuite-go/ffmpeg), which have the LGPL licence. The reader for camera photos is a port of LibRaw, which also has the LGPL licence. The standard PictureMagic program does not contain them, thus its more permissive licence stays the same. The readers for documents need several other libraries and fonts, which make the program larger.

## Licence

The files use three types of licences: the [ImageMagick License](../LICENSE), the LGPL for the directories [internal/heif](internal/heif/LICENSE) and [internal/libraw](internal/libraw/LICENSE), and BSD licences for the encoders in [internal/kvazaar](internal/kvazaar/LICENSE) and [internal/rav1e](internal/rav1e/LICENSE). If you give this program to other people, obey the LGPL.

Patents can apply to HEVC, which HEIC files use. The rules are different in each country. AVIF has a [free patent licence](internal/rav1e/PATENTS).

## More information

[DETAILS.md](DETAILS.md) has the technical information for developers.

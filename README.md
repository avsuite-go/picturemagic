# PictureMagic

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/avsuite-go/brand/main/picturemagic/logo-dark.svg">
  <img src="https://raw.githubusercontent.com/avsuite-go/brand/main/picturemagic/logo-light.svg" alt="PictureMagic logo" width="420">
</picture>

<img src="https://raw.githubusercontent.com/avsuite-go/brand/main/picturemagic/gopher.svg" alt="The PictureMagic gopher, with a top hat, a picture and a magic wand" width="150" align="right">

PictureMagic reads, changes and writes pictures. It is a port of [ImageMagick](https://imagemagick.org) 7 to the Go language: one program that needs no C compiler and no separate libraries.

**This is not the official ImageMagick project.** ImageMagick Studio LLC does not make or endorse it.

## What it can do

- **Convert** pictures between common formats, such as JPEG, PNG, GIF, TIFF and BMP.
- **Change** the size and the shape, and correct the colors.
- **Improve** pictures: blur, sharpen, and combine several pictures.
- **Draw** shapes and write text on pictures.
- **Arrange** many pictures on one page, with frames and names.
- **Examine** pictures, and show their properties.

The command line follows the rules of the `magick` command.

## Status

You can use the project now, but it is not complete. Some formats and operations are not ready. The command `picmagic -list format` shows the formats that you can use.

The tests compare the results with those of ImageMagick 7.1.2-39.

## Try it

Download the [nightly release](https://github.com/avsuite-go/picturemagic/releases/tag/nightly) for Linux, Windows or macOS, and unpack it. It has the newest version that passed all tests.

Or install [Go](https://go.dev/dl) 1.27 or later, and then install the command:

```
GOEXPERIMENT=simd go install github.com/avsuite-go/picturemagic/cmd/picmagic@latest
```

The setting `GOEXPERIMENT=simd` makes the program faster. In PowerShell, use `$env:GOEXPERIMENT = "simd"` before `go install`.

Make a picture smaller, turn it, write a text on it, make an overview of many pictures, and show information about a picture:

```
picmagic photo.png -resize 50% small.jpg
picmagic photo.png -rotate 90 turned.png
picmagic photo.png -gravity south -pointsize 40 -annotate 0 "Summer" named.png
picmagic montage *.jpg -geometry 200x200+5+5 overview.png
picmagic identify small.jpg
```

Go programs can also use PictureMagic as a library.

**HEIC and AVIF** pictures, the **raw photos of cameras** and **videos** need a [separate version of the program](media/README.md), because these formats have other licences.

## Licence

The licence is the [ImageMagick License](LICENSE), which permits use in commercial products. [NOTICE](NOTICE) has the names of the owners of the original code.

The [brand repository](https://github.com/avsuite-go/brand) has the logo. The gopher is based on the Go gopher by [Renee French](https://reneefrench.blogspot.com/), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

## More information

[DETAILS.md](DETAILS.md) has the technical information for developers.

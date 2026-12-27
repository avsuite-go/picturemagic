# PictureMagic with more formats

This directory has a second version of the PictureMagic program. It also reads the pictures of current telephones and websites.

## What it can do

- **HEIC and HEIF**, the format of photographs from iPhones and many other cameras.
- **AVIF**, a format of websites with very small files.
- **AVCI**, an older format of some cameras.

It also reads animations and transparent pictures in these formats. It cannot write them yet.

## Try it

Install [Go](https://go.dev/dl) 1.27 or later, and then install the command:

```
go install github.com/avsuite-go/picturemagic/media/cmd/picmagic@latest
```

Change a photograph to JPEG:

```
picmagic photo.heic photo.jpg
```

## Why this is separate

These formats use the decoders of [ffmpeg-go](https://github.com/avsuite-go/ffmpeg), which have the LGPL licence. The standard PictureMagic program does not contain them, thus its more permissive licence stays the same.

## Licence

The files use two licences: the [ImageMagick License](../LICENSE), and the [LGPL](internal/heif/LICENSE) for the directory `internal/heif`. If you give this program to other people, obey the LGPL.

Patents can apply to HEVC, which HEIC files use. The rules are different in each country.

## More information

[DETAILS.md](DETAILS.md) has the technical information for developers.

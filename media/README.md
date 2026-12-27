# PictureMagic with more formats

This directory has a second version of the PictureMagic program. It also reads the pictures of current telephones and websites, and it writes HEIC photographs.

## What it can do

- **HEIC and HEIF**, the format of photographs from iPhones and many other cameras.
- **AVIF**, a format of websites with very small files.
- **AVCI**, an older format of some cameras.

It also reads animations and transparent pictures in these formats.

It writes HEIC and HEIF. It cannot write AVIF and AVCI yet.

## Try it

Install [Go](https://go.dev/dl) 1.27 or later, and then install the command:

```
go install github.com/avsuite-go/picturemagic/media/cmd/picmagic@latest
```

Change a photograph to JPEG:

```
picmagic photo.heic photo.jpg
```

Make a small HEIC file from a JPEG photograph:

```
picmagic photo.jpg -quality 60 photo.heic
```

## Why this is separate

These formats use the decoders of [ffmpeg-go](https://github.com/avsuite-go/ffmpeg), which have the LGPL licence. The standard PictureMagic program does not contain them, thus its more permissive licence stays the same.

## Licence

The files use three licences: the [ImageMagick License](../LICENSE), the [LGPL](internal/heif/LICENSE) for the directory `internal/heif`, and the [BSD licence](internal/kvazaar/LICENSE) for the directory `internal/kvazaar`. If you give this program to other people, obey the LGPL.

Patents can apply to HEVC, which HEIC files use. The rules are different in each country.

## More information

[DETAILS.md](DETAILS.md) has the technical information for developers.

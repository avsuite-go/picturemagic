# PictureMagic

PictureMagic reads, changes and writes images. It is a port of [ImageMagick](https://imagemagick.org) to the Go language. You
do not need a C compiler or other libraries.

It reads and writes common image formats. It can resize, crop, rotate and distort images, change their colors, reduce the number of
colors, and show information. The command line follows the rules of `magick`.

**The project is not complete.** More formats and options come regularly. `picmagic -list format` shows the formats that you can use.

```sh
go install ./cmd/picmagic
picmagic photo.png -colors 16 small.png
```

- The results are the same as those of ImageMagick 7.1.2-39. The tests compare them.
- Go programs can use it as a library.
- [DETAILS.md](DETAILS.md) has the technical information, and tells how to help.

PictureMagic is not the official ImageMagick project. It uses the [ImageMagick License](LICENSE). [NOTICE](NOTICE) has the names of
the owners of the original code.

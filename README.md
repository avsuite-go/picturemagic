# PictureMagic

PictureMagic reads, changes and writes images. It is a port of [ImageMagick](https://imagemagick.org) to the Go language. You
do not need a C compiler or other libraries.

**The project is at its start.** It can change images between PNG and the PBM, PGM, PPM, PNM, PAM, PFM and PHM formats. It can
also resize, crop, trim, extend, turn, mirror, shear and distort images, change colors, brightness and contrast, join and split
lists of images, and show information. The command line follows the rules of `magick`. BMP, GIF and TIFF come next.

```sh
go install ./cmd/picmagic
picmagic photo.png -colors 16 small.png
picmagic identify small.png
picmagic mogrify -resize 50% *.png
```

- The results are the same as those of ImageMagick 7.1.2-39. The tests compare them.
- Go programs can use it as a library.
- [DETAILS.md](DETAILS.md) has the technical information, and tells how to help.

PictureMagic is not the official ImageMagick project. It uses the [ImageMagick License](LICENSE). [NOTICE](NOTICE) has the names of
the owners of the original code.

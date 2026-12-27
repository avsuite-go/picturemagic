# Technical details of `profile`

`profile.Apply` adds a profile to an image, `profile.Remove` removes profiles, and `profile.Texts` gives the texts in a color profile.
The options `-profile`, `+profile` and `-black-point-compensation` use the first two functions. Escapes such as `%[icc:description]` use
the last one.

| File | Contents |
|---|---|
| `profile.go` | The functions, the errors and the metadata of the results |
| `convert.go` | The conversion of the samples |

## Rules for a color profile

| Image | New profile | Result |
|---|---|---|
| No color profile | Color profile | The image gets the profile. The samples do not change |
| Color profile | Different color profile | The samples change to the colors of the new profile |
| Color profile | The same bytes | No change |
| No color profile | Device link | The samples change. The image does not get the profile |

The setting `-intent` selects the method for colors that the destination cannot show. The usual method is perceptual.

If a profile is damaged, the program shows a message and continues with the same image. If a profile is for colors that an image cannot
have, or if two profiles do not agree, the program stops with an error. This is the same as in ImageMagick.

For a gray image, ImageMagick writes the last color of the result to all color channels. The port does the same.

A profile of Photoshop (`8bim`) can have a copy of the color profile. `raster.Metadata.SetProfile` and
`raster.Metadata.RemoveProfile` keep the two in agreement.

## Conversion

The module `imagelibs/lcms`, a port of Little CMS 2.20, calculates the colors. One transform is sufficient for all rows, and the rows are
parallel. Each part of the image has its own buffers with numbers of 64 bits.

The results are equal to those of the C program, without a tolerance. `scripts/build-reference.sh` builds Little CMS with the same
functions for `pow`, `exp` and `log` as the port, because the results of these functions depend on the C library of the system.

## Formats

The package `format/meta` reads and writes the formats `ICC` and `ICM`, which have only a color profile. ImageMagick has more
formats of this type, such as `IPTC`, `XMP` and `8BIM`. The port does not have them yet, thus `-profile` cannot read such a file.

## Tests

`reftest.Profile` gives the color profiles of the tests. They are in the module `lcms`, so this repository has no copy.

## Measured speed

These are the times for 1000×1000 pixels on an Intel Xeon with 4 processors. The port uses all processors. The C program uses one,
because the reference build does not have OpenMP.

| Conversion | Port | C program |
|---|---|---|
| Screen to screen (`sRGB` to `test5`) | 51 ms | 160 ms |
| Screen to four inks (`sRGB` to `test1`) | 99 ms | 300 ms |
| Four inks to screen (`test1` to `sRGB`) | 112 ms | 290 ms |
| Screen to gray (`sRGB` to `Gray22`) | 39 ms | 160 ms |
| Screen to Lab (`sRGB` to `Lab4`) | 60 ms | 250 ms |

Almost all of the time is in `lcms`. The copy between the image and the buffers uses approximately 5%.

```sh
go test ./profile -run '^$' -bench . -benchmem
```

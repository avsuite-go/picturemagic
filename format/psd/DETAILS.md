# Technical details of `format/psd`

The names are PSD and PSB. Both have the same reader and writer. A PSB file has sizes with 64 bits, thus its sides can have 300000
pixels. A PSD file can have 30000 pixels. The writer selects PSB for a larger image.

## Images of a file

The first image is the full picture. The other images are the layers, from the bottom to the top. `raster.Metadata.Layer` has the
method of a layer, its opacity and its position. The reader multiplies the alpha channel by the opacity and by the mask. The writer
does the opposite, thus a second file has the same samples.

If a file has no full picture, the reader puts the layers together.

If there is only one image, the writer also makes a layer from it.

| Part | File |
|---|---|
| Header, palette, resources and full picture | `decode.go`, `encode.go` |
| Layers | `layers.go`, `record.go` |
| Compression | `plane.go`, `pack.go` |
| Color space, depth and palette of the file | `unify.go` |
| Additional information of a layer | `info.go` |

## Layers in TIFF files

The tag 37724 of a TIFF file can have layers. `ReadLayers` and `WriteLayers` read and write the data after the key `Layr`. They accept
the two orders of the bytes.

All images of a file must have the same color space, depth and palette. Call `Unify` before `WriteLayers`. Then write the first image
of the result as the image of the TIFF file, without a change of its color space, its depth or its palette.

## Settings

| Setting | Effect |
|---|---|
| `psd:additional-info` | `all` keeps the information that the port does not know. `selective` keeps the parts that do not depend on the samples. The usual value removes the information. |
| `psd:alpha-unblend` | `off` keeps the effect of the white background in the full picture. |
| `psd:layer.opacity` | The opacity of a layer, from 0 to 65535. |
| `psd:preserve-opacity-mask` | `true` keeps the masks for the writer. |
| `psd:replicate-profile` | `true` gives all profiles to the layers. |
| `psd:write-layers` | `false` writes only the full picture. |

The quality from 1 to 9 is the level of the compression ZIP. The full picture gets the compression RLE if you select ZIP.

## Differences from ImageMagick

- The port does not keep the additional channels, for example those with a spot color.
- If a mask has the value 255 outside of its area, the layer is fully visible there. ImageMagick multiplies the alpha channel by 0.21.
- If one image has colors, all images in the file have colors. If all images are gray, the layers are also gray. ImageMagick writes
  different layers in one file, and its reader does not accept such a file or shows incorrect samples.
- A layer has the same depth as the full picture. If the depth is less than 8, the port writes 8 bits. The exception is a depth of 1
  if all pixels are black or white.
- The port writes the depth 1 also after it reads a file with one bit. ImageMagick writes the depth 8 with samples of one bit.
- The reader accepts samples of one bit with the compression ZIP. ImageMagick shows incorrect pixels.
- The setting `psd:layer.opacity` does not change the full picture. ImageMagick changes it if there is only one image.
- If a layer does not have the color space of the file, the writer converts it. ImageMagick does not convert the layers.

## Comparison with the C program

The tests write files with all types of colors, depths and compressions. The samples of the reader are equal to those of the C program.
The bytes of the writer are also equal, but not for the compression ZIP, because the libraries are different.

The reader was also compared with 715 files of the projects `psd-tools` and `oov/psd`. All results are equal, with the exception of
the masks from the list above.

## Measured speed

The times are for three images with 1920×1080 pixels and an alpha channel, on a shared server with four processors.

| Bits | Compression | Read | Write |
|---|---|---|---|
| 8 | none | 17 ms | 24 ms |
| 8 | RLE | 22 ms | 41 ms |
| 8 | ZIP | 36 ms | 117 ms |
| 16 | none | 31 ms | 33 ms |
| 16 | RLE | 44 ms | 53 ms |
| 16 | ZIP | 56 ms | 138 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/psd`.

# Technical details of `raster`

This package has the image type. [The main details](../DETAILS.md) tell how the samples, the palette and the metadata operate.

## Masks

An image can have two masks. Each one is a separate slice with one sample for each pixel, and `nil` if there is no mask. Thus an image
without masks uses no more memory, and the loops of the operations do not change.

| Field | Option | Function |
|---|---|---|
| `WriteMask` | `-write-mask`, `-clip-mask`, `-region` | A white pixel does not change. A black pixel changes fully. |
| `ReadMask` | `-read-mask` | Statistics, metrics and the methods `Copy` and `Intensity` use only the brighter half of the values. |

An operation has one of these relations to the masks:

- It changes the samples, but not the size or the positions. It calculates the full result, and then `Image.Protect` puts the
  protected pixels back. The command line does this for all options that use `Single`. An operation that has several steps calls the
  function after each step, or uses `Image.Steps`. Then the subsequent step gets the same samples as in ImageMagick.
- It moves the pixels, such as a crop, a flip or a resize. `Image.Together` gives the masks to the operation as two more channels.
  Thus the operation needs no code for the masks.
- It makes a new image, such as `-border`, `-extent` or `-append`. The result has no masks. The options use `Fresh`.
- It measures the image. `Image.Visible` returns only the pixels that the read mask accepts.

### Calculation

For a mask value `w` and an old alpha value `a`, both from 0 to 1, the part of the old color is `k = w·a`. The new color is
`k·old + (1-k)·alpha·new`, and the alpha value is always the old one. If `w` is 0, the pixel gets the new color and the new alpha value.
As in ImageMagick, the colors of pixels that are not opaque thus become darker when the mask is gray.

### Differences from ImageMagick

ImageMagick applies the mask each time that it writes a row to memory. Some of its operations write the same row several times. The port
does this only after each step of an operation, thus these results are different at protected pixels:

- Images that are not opaque, with the operations that make a palette (`-posterize`, `-colors`, `-type`, `-monochrome`, `-kmeans`), and
  with `-colorize`, `-cycle`, `-despeckle`, `-blue-shift`, `-wavelet-denoise`, `-segment` and `-color-threshold`.
- A gray mask with the operations that make a palette, and with `-morphology Distance` and `-clahe`.
- Images with a palette, with the options that change levels.
- `-integral`, `-complex`, `-layers dispose`, and also `-poly` and `-evaluate-sequence` for images with different sizes or color spaces.
- `-compose SaliencyBlend` does not use the read mask.
- After `+read-mask`, ImageMagick keeps a write mask that has an effect on only some operations. The port removes the two masks.

`-clip` and `-clip-path` need a path in the Photoshop resources of the file. The port cannot draw this path yet, and gives an error.
For an image without a path, the error is the same as in ImageMagick.

`go test ./raster -run '^$' -bench .` measures the masks.

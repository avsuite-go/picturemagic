# Technical details of `channels`

This package divides images into channels, and makes images from channels. It does not convert colors: it only copies samples.

- `Separate` returns one gray image for each selected channel.
- `Combine` uses the brightness of each image as one channel of the result. The channels have the order of the color space, and alpha is
  the last. Give it a color space, or use `CombinedSpace`, which selects the space in the same way as ImageMagick.
- `Mix` reads an expression such as `red<=>blue`. The comment of the function has the syntax. The method `mixer.advance` divides the
  expression into words, and `mixer.part` does the work of one part.

Some behavior of ImageMagick is not usual, and the port does the same:

- If there are too few images for `Combine`, the other channels keep the samples of the first image.
- If an image for `Combine` is smaller than the first, its last row repeats below it. On its right, the samples of the first image stay.
- In an expression, a space must be before `|` and `>` if a name is before them. Without the space, the name is not known.

`Mix` can also read and write the masks of an image. A write mask that an expression makes protects no pixels, but it replaces the mask of
an option.

The port has no channels for other data (meta channels). `Combine` ignores the images for such channels, and `Mix` returns
`errors.ErrUnsupported`.

The tests compare all functions with the C program. For a color image of 1920×1080 pixels, on a shared server with four processors,
`Separate` uses 18 ms, `Combine` 24 ms, and the exchange of two channels 23 ms.

Run the benchmarks with `go test -run '^$' -bench . ./channels`.

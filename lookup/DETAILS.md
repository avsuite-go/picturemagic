# Technical details of `lookup`

This package replaces colors with colors from a table. The table is a second image. `lookup.Clut` changes each channel separately and
uses a line of colors. `lookup.Hald` uses the three color channels together, and its table is a cube of colors in a flat image.

- `Clut` first reads 65,536 colors from the table. After that, each sample needs only one access to the memory.
- `Hald` reads four positions of the table for each pixel, and mixes them. `transform.Sampler` calculates the colors between the pixels
  of the table.
- `ErrTable` tells that a sample is too large for a position in the table.

Some behavior of ImageMagick is not usual, and the port does the same:

- The functions do not convert between color spaces. They only set the color space of the result.
- The gray channel of a gray image always changes, also if the selection of channels does not include it.
- `Hald` always adds an alpha channel. The alpha values come from the table, and the alpha values of the image have no effect.

Time for a color image with 1920 × 1080 pixels on 4 processors: 32 ms for `Clut` and 370 ms for `Hald`. The C program needs 750 ms for
the second one.

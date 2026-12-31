# PCL writer

This package writes the Printer Control Language, version 5c. Many laser printers use it. The bytes are the same as those of ImageMagick.
The reader is in the [module media](../../media/pcl/DETAILS.md).

Each image is a page of its own. The writer selects the smallest type of pixels that has all colors: black and white, a palette with not
more than 256 colors, or 24 bits for each pixel.

| Setting | Effect |
| --- | --- |
| `density` | The number of dots in an inch. The usual value is 75. Printers permit only 75, 100, 150, 200, 300 and 600. |
| `pcl:fit-to-page` | The value `true` gives the image the size of the page. |
| Compression | `None` keeps the bytes. `RLE` uses PackBits. All other methods write only the differences between the rows. |

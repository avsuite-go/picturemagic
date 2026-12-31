# PDF writer

This package writes the formats PDF, PDFA, AI and EPDF. The [reader](../../media/pdf/DETAILS.md) is in the module `media`. The bytes are the same as those of ImageMagick, with
these exceptions:

- **Method Zip.** The compressed bytes are different, but the data in them is the same. The tests compare the data.
- **Method JPEG 2000 with colors that sRGB does not have.** ImageMagick writes samples that are too large, which damages the image.
  PictureMagic limits the samples.
- **Names of the images.** The name of the first image in a file is always `Im0`. If ImageMagick writes each image to its own file, the
  name has the number of the scene.

## Structure

| File | Contents |
| --- | --- |
| `encode.go` | The objects of a document: the pages, the pixels, the color spaces, the thumbnails and the table of positions |
| `information.go` | The title, the times and the XMP description |

The writers of PDF and [PostScript](../ps/DETAILS.md) use the same packages:

- `format/internal/page` calculates the position of the image and its label on the paper.
- `format/internal/filter` compresses the pixels.
- `format/internal/lzw` has the method LZW, also for TIFF files.
- `format/internal/pagetest` has the images for the tests.

## The table of LZW

A hash table with 2^14 entries finds the known texts. The other method was a table with one entry for each possible text (2^20 entries).
The benchmarks used 3 MB of synthetic data, and also 3 kB. These are the times on one core at 2.6 GHz:

| Data | Hash table | Table with all texts |
| --- | --- | --- |
| Equal bytes | 15 ms | 54 ms |
| Smooth colors | 37 ms | 77 ms |
| Noise | 41 ms | 56 ms |
| Noise, 3 kB | 0.06 ms | 1.6 ms |

To measure again, use `go test ./format/internal/filter -bench LZW`.

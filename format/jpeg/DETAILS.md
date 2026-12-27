# Technical details of `format/jpeg`

The names are JPE, JPEG, JPG, JPS, MPO and PJPEG. MPO has several pictures and only a reader. PJPEG writes a progressive file. The
package uses the library `github.com/avsuite-go/imagelibs/jpeg` for the compression.

## Settings of the reader

| Setting | Effect |
|---|---|
| `jpeg:size` | Makes the picture smaller during the read, in steps of 1/8, but not smaller than this size. This saves time. |
| `jpeg:colors` | Makes a palette with this number of colors. |
| `jpeg:block-smoothing`, `jpeg:fancy-upsampling` | The value `false` stops this method. |
| `jpeg:dct-method` | Selects the algorithm: `islow`, `ifast` or `float`. |
| `colorspace` | The value `YCbCr` keeps the samples of the file. |
| `profile:skip` | Ignores the profiles `icc`, `iptc` and `app`. |

## Settings of the writer

| Setting | Effect |
|---|---|
| `quality` | The form `80x60` gives a different quality to the colors. |
| `sampling-factor`, `jpeg:sampling-factor` | The sampling factors, such as `2x2,1x1,1x1`. |
| `jpeg:extent` | Finds the best quality for a file that is not larger than this size. |
| `jpeg:optimize-coding` | The value `false` selects the usual Huffman tables. This saves time, but the file is larger. |
| `jpeg:arithmetic-coding`, `jpeg:restart-interval` | Selects the entropy coding and the restart interval. |
| `jpeg:high-bit-depth` | Permits more than 8 bits for each sample. |
| `jpeg:q-table` | The name of an XML file with quantization tables. |
| `jpeg:dct-method` | The same as for the reader. |

The compression `LosslessJPEG` with a quality of 100 or more makes a file without loss. The quality divided by 100 is the number of
the predictor.

## Special behavior

- The start of the file is the same for JPEG and MPO. The reader for MPO operates only if the caller gives this name.
- If there is no other setting, the writer uses the sampling factors of the source file. The reader keeps them in the property
  `jpeg:sampling-factor`.
- An alpha channel has no effect in a JPEG file.
- JPS puts all images side by side in one picture. The C program then also writes the other images as separate files. The port does not
  do this.
- The library can read some sampling factors that it cannot write. To write such an image, set `sampling-factor`. ImageMagick does the
  same.
- If the end of a file is missing, the reader fills the picture, and gives no error. ImageMagick does the same, with a warning.
- ImageMagick changes the orientation and the resolution with the EXIF data, and changes the EXIF data in the writer. The port does
  not do this yet.

## Comparison with the C program

The samples, the metadata and the bytes of the written files are the same as those of the C program with libjpeg-turbo 3.2.2. The script
`scripts/build-reference.sh` builds this version of the library with the interface of libjpeg 8. Other versions can give other bytes.

## Measured speed

The times are for a picture of 1920×1080 pixels, on a shared server with four processors.

| Picture | Read | Write | Write progressive |
|---|---|---|---|
| Gray | 18 ms | 24 ms | 55 ms |
| Color | 32 ms | 38 ms | 75 ms |
| CMYK | 79 ms | 92 ms | 205 ms |
| Color, progressive | 45 ms | | |

The library uses most of the time. The change of the samples uses less than 15% of the time.

Run the benchmarks with `go test -run '^$' -bench . ./format/jpeg`.

# Technical details of `format/jp2`

The names are J2C, J2K, JP2, JPC, JPM and JPT. The package uses the library `github.com/avsuite-go/imagelibs/openjpeg` for the
compression.

As in ImageMagick, only the name J2K writes a code stream. The other names write a JP2 file. The reader finds the type of the data from
the start of the file. The name JPT always gives an error, because ImageMagick has no decoder for this type.

## Settings of the reader

| Setting | Effect |
|---|---|
| `jp2:reduce-factor` | Divides the size by 2 for each step. This saves time. |
| `jp2:quality-layers` | The number of quality layers to read. |
| `extract` | The area to read. |
| `jp2:assume-alpha` | The value `true` uses an unknown last component as the alpha channel. |

## Settings of the writer

Without a setting, the file has no loss. The same occurs with a quality of 100.

| Setting | Effect |
|---|---|
| `quality` | The signal-to-noise ratio in decibels. |
| `jp2:quality` | The same for each quality layer, such as `30,40,50`. |
| `jp2:rate` | The compression ratio of each quality layer, such as `20,10,1`. The quality has priority. |
| `jp2:number-resolutions` | The number of resolutions. |
| `jp2:progression-order` | `LRCP`, `RLCP`, `RPCL`, `PCRL` or `CPRL`. |
| `extract` | The size and the position of the tiles. |
| `sampling-factor` | The distance between the samples. |

## Special behavior

- A picture with 12 bits and with one of the sizes for digital cinema gets the applicable profile. `jp2:rate` then has no effect.
- An image in the color space YUV keeps its samples, but it loses the alpha channel.
- ImageMagick writes a damaged file for some pictures with very strong noise. The port writes such a picture with more guard bits. The
  result is correct.
- The library refuses some pictures with more than 16 bits for each sample.
- The reader ignores the components that are not a color or the alpha channel.
- The port cannot read one tile with a number after the name of the file, such as `picture.jp2[2]`.

## Comparison with the C program

The samples, the metadata and the bytes of the written files are the same as those of the C program with OpenJPEG 2.5.4. The one difference
is a file in the color space YUV with samples out of the range: the bytes are different, but the pictures are the same. The script
`scripts/build-reference.sh` builds this version of the library.

## Measured speed

The times are for a picture of 1920×1080 pixels, on a shared server with four processors.

| Picture | Read, no loss | Read, ratio 20 | Write, no loss | Write, quality 40 |
|---|---|---|---|---|
| Gray | 52 ms | 13 ms | 54 ms | 55 ms |
| Color | 114 ms | 39 ms | 123 ms | 122 ms |
| Color, 16 bits | 286 ms | 54 ms | 283 ms | 279 ms |

The library uses most of the time.

Run the benchmarks with `go test -run '^$' -bench . ./format/jp2`.

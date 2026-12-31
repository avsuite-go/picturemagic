# Camera RAW reader

ImageMagick uses the library LibRaw to read the raw files of digital cameras. This package does the same work in Go. There is no writer,
because ImageMagick also has none.

## How it operates

1. `libraw.Open` finds the camera, the position of the data and the properties. It does not decode the samples.
2. `File.Decode` decompresses the samples of the sensor. Then it corrects the levels and the white balance, calculates the missing colors, and
   changes the colors to SRGB.
3. `camera` copies the samples, the profiles and the properties to a `raster.Image`.

| Files in `internal/libraw` | Function |
| --- | --- |
| `identify*.go`, `makers.go`, `normalize_model.go` | Find the maker and the model, and select the size and the decoder. |
| `tiff*.go`, `exif.go`, `makernotes.go`, `ciff.go`, `cr3_parser.go`, `misc_parsers.go` | Read the structure of the files. |
| `canon.go`, `nikon.go`, `sony.go`, … | Read the notes of each maker about the lens and the colors. |
| `raw_*.go`, `crx*.go`, `fuji_compressed.go`, `pana8.go`, `ljpeg.go`, `fp_dng.go`, … | Decode the samples. The table in `loaders.go` has all decoders. |
| `demosaic*.go` | Calculate the missing colors. |
| `process.go`, `white_balance.go`, `matrices.go`, `colordata.go` | The levels and the colors. |
| `thumbnail.go` | The small pictures in the file. |

## Formats

3FR, ARW, CR2, CR3, CRW, DCR, DCRAW, DNG, ERF, FFF, IIQ, K25, KDC, MDC, MEF, MOS, MRW, NEF, NRW, ORF, PEF, RAF, RAW, RMF, RW2, RWL, SR2, SRF, SRW
and STI. The decoder examines the contents. Thus the extension can be that of a different camera.

The extension selects the package, because many of these files start as a TIFF file. For seven formats the start of the file is sufficient.

## Settings

| Setting | Effect |
| --- | --- |
| `dng:use-camera-wb` | Use the white balance of the camera. The usual value is `true`. |
| `dng:use-auto-wb` | Calculate the white balance from the picture. |
| `dng:no-auto-bright` | Do not change the brightness. |
| `dng:output-color` | The color space: 0 (color of the sensor), 1 (SRGB, usual), 2 (Adobe RGB), 3 (Wide Gamut), 4 (ProPhoto), 5 (XYZ), 6 (ACES), 7 (DCI-P3) or 8 (Rec. 2020). |
| `dng:interpolation-quality` | The method for the missing colors: -1 (none), 0 (linear), 1 (VNG), 2 (PPG), 3 (AHD, usual), 4 (DCB), 11 (DHT) or 12 (AAHD). |
| `dng:max-raw-memory` | The limit for the memory in megabytes. The usual value is 2048. |
| `dng:read-thumbnail` | Also store the small picture in the profile `dng:thumbnail`. |
| `dng:read-thumbnails` | Read only the small pictures. |

The names can also have `_` in place of `-`. For Fujifilm X-Trans sensors, the methods 0 to 2 calculate one pass and the others three passes.

## Limits

These files are not supported:

- X3F files from Sigma cameras. The usual LibRaw also refuses them.
- Nikon files with the high-efficiency compression (HE and HE*), and DNG files with JPEG XL.
- GoPro GPR files.
- Movies from digital cinema cameras.

## Differences from ImageMagick

- `dng:max-raw-memory` has an effect. ImageMagick sets it too late.
- A JPEG thumbnail stays as it is in the file. LibRaw adds an Exif header to some thumbnails.
- With `dng:read-thumbnails`, the pictures have the format of the file and not the format JPEG.
- The methods DHT and AAHD operate correctly for old Fujifilm sensors with rotated pixels. LibRaw makes a green picture.
- The format DCRAW does not start the external program.
- If a part of the data is damaged, ImageMagick writes a warning. The port only decodes the remaining part.

## Tests and comparison with LibRaw

- `TestDecode` in `internal/libraw` makes 62 small files for almost all decoders. The test has the hashes of the pictures that LibRaw makes.
- `TestPhotos` compares photos from [rawsamples.ch](https://www.rawsamples.ch). The photos are not in the repository. Download them, and set
  the variable `LIBRAW_PHOTOS` to their directory. The file `testdata/photos.txt` has the names and the hashes.
- 132 photos from cameras of 19 makers had the same samples as with LibRaw 0.22.3. The properties and the settings were the same as in ImageMagick.
- Approximately 6,800 damaged files caused no crash and no endless loop.

All products have an explicit conversion before an addition, thus processors with fused operations give the same samples. The command
`GOAMD64=v3 go test ./internal/libraw` examines this on amd64. The function `pow32` gives the same bits as the function `powf` of the GNU C library. A more exact function changes some pixels.

## Measured speed

The times are for the full command with the usual settings, on a server with four processors. LibRaw uses one processor.

| Photo | Megapixels | Port | ImageMagick with LibRaw |
| --- | --- | --- | --- |
| Canon EOS 20D | 8 | 0.76 s | 0.97 s |
| Canon EOS R6 | 20 | 1.2 s | 2.2 s |
| Canon EOS 6D | 20 | 1.7 s | 2.4 s |
| Sony ZV-1 | 20 | 1.5 s | 2.2 s |
| Panasonic GH2 | 16 | 1.4 s | 2.5 s |
| Nikon D800 | 36 | 2.2 s | 3.5 s |
| Fujifilm X-T10 (X-Trans) | 16 | 3.3 s | 11.4 s |

The method DHT needs 2.9 s for a photo with 20 megapixels (LibRaw: 4.2 s), and AAHD needs 3.4 s (LibRaw: 6.7 s). `BenchmarkDecode` in
`internal/libraw` measures the usual method for the two types of sensors.

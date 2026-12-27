# Technical details of `format/jxl`

The name is JXL. The package uses the library `github.com/avsuite-go/imagelibs/jxl` for the compression. A file can have one image or
an animation, with or without a container.

## Settings of the writer

| Setting | Effect |
|---|---|
| `quality` | The value 100 makes a file without loss. Without this setting, the distance is 1, which is almost the same as the quality 90. |
| `jxl:distance` | The permitted loss, from 0 (no loss) to 25. It has priority over all quality settings. |
| `jxl:quality` | The same as `quality`, but only for this format. It can have a fraction. |
| `jxl:effort` | The time for the compression, from 1 to 10. The usual value is 7. |

The reader has no settings.

## Samples

| Depth of the image | Samples in the file |
|---|---|
| 1 to 8 bits | 8 bits |
| 9 to 16 bits | 16 bits, or floating-point numbers of 32 bits if the property `quantum:format` is `floating-point` |
| More than 16 bits | Floating-point numbers of 32 bits |

The writer changes images that are not gray, sRGB or linear RGB to sRGB.

If a file with loss has an ICC profile, the reader gives sRGB samples. For floating-point numbers, it gives linear samples.

## Animations

- The size of the page of the first image is the size of the animation. If there is no page, all images must fit.
- The writer puts each image on a canvas, and stores full frames. The C program stores the parts, and the reader makes the same frames
  from them. Thus the files are different, but the frames are the same.
- The time base of the first image is applicable to all images. A frame that is not the last one has a duration of one tick or more.

## Differences from the C program

- For files with less than 8 bits for each sample, or with alpha that is already part of the colors, libjxl adds noise before it
  rounds to 8 bits. The port does not.
  The difference is not more than one step of 8 bits.
- A linear gray image stays linear. The C program calls it gray, and its writer applies the transfer curve again if there is alpha.
- If the library cannot use an ICC profile for a file with loss, the writer gives an error. The C program calculates with such a profile.
  This occurs for profiles with large tables. A file with the quality 100 can have all profiles.
- The writer ignores `jxl:decoding-speed`.
- The largest image has 2^28 pixels.

## Comparison with the C program

The tests use libjxl 0.13.0. The script `scripts/build-reference.sh` builds it. The C program reads the files of the port and its own
files, and the images are the same if there is no loss. With loss, the bytes are different, because the port has its own encoder. Its
mean error is between 0.6 and 1.3 times that of libjxl with the same settings.

## Measured speed

The times are for a color picture of 1920×1080 pixels with 8 bits, on a shared server with four processors.

| Operation | With loss | Without loss |
|---|---|---|
| Read | 38 ms | 123 ms |
| Write, effort 3 | 185 ms | 226 ms |
| Write, effort 7 | 278 ms | 486 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/jxl`.

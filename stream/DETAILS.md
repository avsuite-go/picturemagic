# Technical details of `stream`

`stream.Encode` changes an image to raw bytes. The tool `stream` writes these bytes to a file. Another program can then read the samples
without a decoder.

The map has one letter for each number of a pixel. A function gets each number from the pixel, and a function for the storage type writes
it. Thus there is no special code for a usual map such as `rgb`.

The types `Float` and `Double` use `quantum:minimum`, `quantum:maximum` and `quantum:scale`. With the usual settings, the result is from 0
to 65535. The bytes of a number start with the low bits.

## Differences from ImageMagick

- ImageMagick writes each row when the decoder has it. The port decodes the full image first. Thus it needs more memory for a large image,
  but it can also write generated images, such as `xc:red`.
- After an error, the port does not write a file. ImageMagick keeps the first part of the file.

## Measured speed

`go test ./stream -run '^$' -bench .` for an image of 1920×1080 random pixels, on a shared server with four processors:

| Output | Time |
|---|---|
| `rgb` with `Char` | 13 ms |
| `rgba` with `Float` | 14 ms |

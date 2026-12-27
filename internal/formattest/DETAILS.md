# Technical details of `formattest`

A package for an image format makes a `Suite` with its files. The suite then has the same tests for each format:

| Method | Function |
|---|---|
| `Decode` | Compares the samples and the metadata of all files with the C program. |
| `Encode` | Compares the bytes of the writers with the C program, for the files of the suite and for all types of images. |
| `Refuse` | Makes sure that the reader and the C program refuse damaged files. |
| `Fuzz` | Reads random data, and makes sure that the reader accepts all files of the writers. |
| `BenchmarkDecode`, `BenchmarkEncode` | Measure an image of 1920×1080 pixels, with and without a palette. |

## Formats that the usual C program does not have

Some formats need a library that the C program of the tests does not have. For these formats, the field `Records` gives a file with
the results of a different C program. These tests always run, because they do not need a C program.

To make the file again, delete it and set `MAGICK_RECORD` to the path of a C program with the library:

```sh
MAGICK_RECORD=/path/to/magick go test ./format/xwd
```

# PostScript writer

This package writes PostScript documents of the levels 1, 2 and 3 (PS, PS2, PS3), the encapsulated formats (EPS, EPS2, EPS3, EPSF, EPSI,
EPI), and the formats with a TIFF preview (EPT, EPT2, EPT3). The reader is in the [module media](../../media/ps/DETAILS.md). The bytes are the same as those of ImageMagick, but
the compressed bytes of the method Zip can be different.

## Structure

- `document.go` has the parts that are the same for all levels. The interface `level` has the parts that are different.
- `level1.go`, `level2.go` and `level3.go` implement the interface. They embed the type `document`.
- `preview.go` puts a document and its preview in one file.
- `procedures/` has the PostScript code that reads the pixels.

The [details of the PDF writer](../pdf/DETAILS.md) describe the packages that the two writers use together.

## Limit

PS3 can use a clip path from a Photoshop profile. ImageMagick does this only if the name of the file selects the path, and this package
does not do it.

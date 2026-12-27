# Technical details of `format/inline`

The formats INLINE and DATA are images as text, for example `data:image/png;base64,iVBORw0...`. Drawings and web pages use such addresses.

## Rules of the reader

- The name after the prefix is an address, or a file with an address: `inline:data:image/png;base64,...` or `inline:address.txt`.
- The address must have a type of an image that the port can read. After that, the data select the format.
- An address cannot contain a second address.

## Rules of the writer

- The data have the format of the file that the program read. The setting `inline:format` selects a different format.
- If the source has no MIME type, the format is PNG. ImageMagick gives an error in this case.

The package [svg](../svg/DETAILS.md) writes images with this format. The package [mvg](../mvg/DETAILS.md) reads the images in drawings with
the function `Read`.

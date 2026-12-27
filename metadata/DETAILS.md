# Technical details of `metadata`

`format` calls this package. `Load` operates after each reader, and `Store` operates before each writer. Thus a new format does not
need its own code for Exif, XMP or Photoshop data.

## After a reader

- Each Exif tag becomes a property, such as `exif:Make`. The tags of the small image in the profile have names such as
  `exif:Thumbnail.Compression`.
- Each text element of an XMP profile becomes a property, such as `dc:format`. The reader ignores the XML attributes.
- The orientation, the resolution, the primary colors and the gamma go to the fields of the image. Their properties then go away. The
  Exif profile has priority over the XMP profile.
- The setting `exif:sync-image` or `tiff:sync-image` with the value `false` prevents the change of the fields.
- A resolution in an XMP profile must be a fraction, such as `300/1`. A number without a denominator has no effect.
- If a PNG file has its own color information, the primary colors and the gamma of the Exif profile have no effect.

## Before a writer

- `Store` changes only the values that are already in a profile. It does not add tags.
- It writes the size, the orientation, the resolution, the primary colors and the gamma to the Exif profile, also to an Exif profile
  in a profile of Photoshop. It writes the resolution and the orientation to an XMP profile.
- The images of the caller do not change.
- If a file has several images, `Store` changes the profiles of all of them. The C program changes only those of the first one.

These rules are those of ImageMagick, and the tests compare them with the C program. The properties of a color profile, such as
`icc:description`, are not there yet.

## Paths of Photoshop

A Photoshop profile can have paths, which are the resources 2000 to 2998. `Property` returns a path as a text. The name of the property
has the smallest number of the resource, the largest number, and then one of these parts:

| Property | Result |
| --- | --- |
| `8BIM:1999,2998:#1` | The first path, as an SVG image. |
| `8BIM:1999,2998:face` | The path with the name `face`. |
| `8BIM:1999,2998:#1`, the end of the line, and `PS` | The first path, as a PostScript procedure. |
| `8BIM:1005,1005` | The bytes of a different resource, until the first byte 0. |

- `knots` reads the records of a path. `syntax` has the parts that are different for the two languages. A new language needs only a new
  value of this type.
- `-clip` and `-clip-path` draw the SVG image with the package `draw`, and use it as the write mask. The path then also becomes a property
  of the image. A later change of the size has no effect on this property, but the port gives the mask the size of the image. This is also
  the rule of ImageMagick.
- `MovePaths` changes the paths after `-extent` and `-trim`. As in ImageMagick, `-crop` does not change them.
- The names in the profile use the character set Mac OS Roman. ImageMagick does not find a name with some of the characters of this set,
  such as `™`, or a name with a letter such as `Ä` that the user writes as `ä`. The port finds these names.
- Without a library for XML, the C program cannot use `-clip`. The program for the tests does not have this library. Thus the tests give
  the path to the option `-draw` of the C program. A program with the library gave the same results as the port for 700 paths with random
  curves, damaged data, and different sizes.

## Measured speed

`Load` uses 27 µs for an Exif profile with 38 tags, on a shared server.
The conversion of a path with 1000 knots to SVG uses 0.23 ms. `-clip` uses 0.08 s for an image with 1920 × 1080 pixels.

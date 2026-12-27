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

## Measured speed

`Load` uses 27 µs for an Exif profile with 38 tags, on a shared server.

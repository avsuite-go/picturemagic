# Technical details of `montage`

`Make` puts small versions of images on one or more pages. The tool `montage` of the command line uses it.

1. Change the size of each image with `transform.Thumbnail`.
2. Calculate the sizes. All tiles have the size of the largest small image, or the size in the option `Geometry` if it is larger. If the
   geometry has no size, each tile has the size of its image.
3. For each page, go through the tiles two times. The first time, calculate the size of the page. The second time, draw the tiles.

A tile has these parts, from the inside to the outside: the image, a border or a frame, and a shadow. In a frame, a border fills the
space around the image. The label is in the frame or below the border.

`Wall` puts images on a page without a regular pattern, for the format ASHLAR. It puts the highest images on the page first. Each image
gets the lowest free position (`skyline`). If there is not sufficient space, all images become smaller, and the work starts again.

The formats VID, ASHLAR and POCKETMOD are in `command/operators/overviews.go`, because they use the settings of the command line.
VID makes a page with labels. POCKETMOD puts eight pages of a small book on each sheet of a PDF file.

`Polaroid` makes a picture with a white border, a text below it, a small bend and a shadow. The option `-preview` is in
`command/operators/preview.go`. A table has the operation for each of its 29 names, and `Session.Operate` does the usual option.

`Metadata.Montage` of a page has the size of the tiles and the names of the files. The format MIFF keeps this information, the format
HTML makes a link for each tile, and `identify -verbose` shows it.

## Differences from ImageMagick

- `identify -verbose` and the formats JSON and YAML show the names of the files, but they do not read these files.
- In HTML, the links keep the slashes in the names of the files. ImageMagick replaces them, and the links then do not operate.
- `-scenes` replaces `%d` in the name of a file, or adds the number after the name. ImageMagick looks for a file without a name.
- VID replaces the escapes in the labels when it writes. ImageMagick writes the text `%f`.
- If the page of `Wall` becomes higher, the new rows have the background color. In ImageMagick, they are black.
- `-preview` replaces the escapes in the label of the picture in the middle. ImageMagick shows the text `%f`. With the name JPEG,
  the pictures have the quality in the label, but ImageMagick uses one quality for all of them. With the name Gamma, the samples can
  be different by 109 of 65535, because ImageMagick uses a table. With the name Shear, the lines above and below the pictures have
  the border color and not white.

## Speed

`go test ./montage -bench .` makes an overview of 20 pictures with 640×480 pixels. On an Intel Xeon with 2.6 GHz and 4 processors:

| Tiles | Time |
|---|---|
| Without a frame | 36 ms |
| With frames | 54 ms |
| With shadows | 70 ms |

The search for the positions of 1000 images in a `Wall` takes 1 ms, or 3 ms with `BestFit`.

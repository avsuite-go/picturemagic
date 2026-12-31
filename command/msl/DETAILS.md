# Technical details of `command/msl`

The tool `conjure` does scripts in the Magick Scripting Language (MSL). A script is an XML file:

```xml
<group>
  <image id="logo" size="20x20" color="red"/>
  <image>
    <read filename="%[in]"/>
    <resize geometry="50%"/>
    <composite image="logo" gravity="southeast"/>
    <write filename="%[out]"/>
  </image>
</group>
```

`picmagic conjure -in a.png -out b.png msl:script.xml` does this script. As in ImageMagick, the prefix `msl:` is necessary, because a
script can write files. The security rules can deny the format `MSL`.

The other tools can also do a script: `picmagic msl:script.xml null:`. Then the script is an image with one black pixel for the command
line, because the script itself writes its images. ImageMagick has an image without samples, and most operations on it give an error.

## Structure

- `conjure.go` has the command line. An option that is not known, such as `-in`, gives a value to the script.
- `script.go` reads the XML file, and keeps a stack with the images and the settings of the open elements `<image>`.
- `elements.go` has the table of the elements. Each line has the attributes, the usual values and the operation.
- `call.go` has the functions that read attributes and do options of the command line.
- `operations.go` has the elements that need more code, such as `<composite>`.

To add an element, add a line to the table. If the command line has the operation, use `call.single` or `call.first` with the option. Then
the script and the command line give the same results. `call.single` removes the other images of the list, and `call.first` keeps them. The
two types are necessary, because ImageMagick does this too.

## Rules from ImageMagick

- After an error, the script stops at the end of the line. A file that is not there gives a message, but the script continues.
- The percent escapes are about the script, and not about the image. Use `<get width="wide"/>` to get the width as `%[wide]`.
- Some attributes lose their decimal places, such as `sigma`. Use `geometry="0x1.5"` to prevent this for `<blur>` and `<emboss>`.
- `channel` has no effect for `<gamma>` and `<normalize>`, and `blend` has no effect for `<composite>`.
- `<gamma>` uses only the first number for all channels.
- `affine`, `align`, `geometry`, `x` and `y` of `<draw>` have no effect. `skewX` and `skewY` use the cosine of the angle.

## Differences from ImageMagick

- An error in the C code makes all elements with the first letter `s` unknown, for example `<set>` and `<sharpen>`. These elements operate
  in the port. `msl_test.go` compares them with the options of the command line.
- `<trim>` removes the border. In ImageMagick it does nothing.
- `<resample geometry="72"/>` uses the number for the two directions. In ImageMagick it is an error.
- `<set>` also accepts the names of properties, such as `<set title="A"/>`.
- `<composite>` and `<map>` give an error if there is no image with the identifier. ImageMagick ignores the element.
- A color that is not correct is an error. ImageMagick ignores it.
- `<gamma>` calculates with the exact samples. ImageMagick first rounds them to 16 bits. The difference is not visible.
- `-seed` has an effect on the random numbers of the script.
- In a file, only the usual XML entities such as `&lt;` are permitted. Thus a script cannot read other files with entities.
- A script cannot read a different script, and a picture file cannot contain the name of a script.
- `bordercolor` of `<color-floodfill>` and `<matte-floodfill>` always has priority. In ImageMagick, a subsequent position replaces it.
- `<annotate>`, `<display>`, `<query-font-metrics>` and the masks of `<set>` give an error, because the port does not have these
  operations yet.

## Measured speed

`go test ./command/msl -run '^$' -bench .` does a script with 201 elements for an image with one pixel. On a shared server with four
processors, it takes 0.28 ms. Thus the operations on the images use almost all of the time of a usual script.

# Technical details of `effects`

| Function | Option | Calculation |
| --- | --- | --- |
| `Swirl`, `Implode`, `Wave`, `Spread` | `-swirl`, `-implode`, `-wave`, `-spread` | Each pixel gets the color from another position. |
| `Shade` | `-shade` | The brightness is the height of a surface. The light gives the new brightness. |
| `Raise` | `-raise`, `+raise` | The edges get a part of white or black. |
| `BlueShift` | `-blue-shift` | Each color moves to the smallest and to the largest of its components. |
| `Shadow` | `-shadow` | The alpha channel becomes larger, and a blur changes it. |
| `Vignette` | `-vignette` | A blur makes the edge of a white ellipse soft. The brightness of the ellipse becomes the alpha channel. |
| `Charcoal` | `-charcoal` | Edges, blur, full contrast, negative, gray. |
| `Sketch` | `-sketch` | Random dots become lines. The image becomes brighter where there are no lines. |
| `Paint` | `-paint` | Each pixel gets the most frequent color near it. |
| `Enhance` | `-enhance` | Each pixel becomes the average of the near pixels with almost the same color. |
| `MotionBlur`, `RotationalBlur` | `-motion-blur`, `-rotational-blur` | Each pixel becomes the average along a line or an arc. |
| `SelectiveBlur`, `BilateralBlur` | `-selective-blur`, `-bilateral-blur` | Each pixel becomes the average of the near pixels with a similar brightness. |
| `Kuwahara` | `-kuwahara` | Each pixel gets the color of the square near it that has the smallest differences. |
| `LocalContrast` | `-local-contrast` | The difference between a pixel and the area around it becomes larger. |
| `Despeckle` | `-despeckle` | Spots become darker or brighter in small steps, along four lines. |
| `WaveletDenoise` | `-wavelet-denoise` | The small details become weaker. |
| `AdaptiveBlur`, `AdaptiveSharpen` | `-adaptive-blur`, `-adaptive-sharpen` | The brightness of the edges gives the size of the area. |
| `GuidedFilter` | `-guided-filter` | The image becomes smooth, but keeps the edges of a different image. |
| `Magnify` | `-magnify` | Each pixel becomes 4 or 9 pixels. The shapes of the lines stay the same. |
| `Morph` | `-morph` | The size and the colors change in steps from one image to the next. |

## Structure

- `move` is the loop for all functions that move colors. A function gives it only the calculation of the position.
- `inside` adds the ellipse for `Swirl` and `Implode`.
- `average` adds colors with weights for the two blur functions. The alpha value is a part of the weight of a color.
- `plane` has one number for each pixel, such as the brightness, and for a border around the image. Thus the program calculates each
  number only one time.
- `similar` is the loop for `SelectiveBlur` and `BilateralBlur`. A function gives it the weight of a near pixel.
- The package `internal/random` makes the random numbers. With a seed, one goroutine makes all numbers. Thus the result does not
  depend on the number of processors, and it is the same as the result of the C program with one thread.

## Differences from ImageMagick

- If `-channel` selects only some channels, ImageMagick ignores the alpha values when it moves the other colors. The port always uses the
  alpha values.
- `Shade` can keep the colors of the image. The command line of ImageMagick does not permit this.
- `Kuwahara` calculates the variance of each square one time, and four pixels use it. ImageMagick calculates it for each pixel again. The
  results are the same.
- ImageMagick sets the percentages 20 and 80 for the last step of `Sketch`, but on the incorrect image. Thus they have no effect. The port
  gives the same result as ImageMagick.

## Speed

These are the times for an image with 1920 × 1080 pixels on 4 processors.

| Function | Time in ms |
| --- | --- |
| `Raise` | 9 |
| `BlueShift` | 18 |
| `Shade` | 26 |
| `Wave`, `Swirl`, `Spread` | 42 to 54 |
| `Paint` with radius 2 | 45 |
| `RotationalBlur` with 5 degrees | 83 |
| `MotionBlur` with sigma 5 | 100 |
| `WaveletDenoise` | 120 |
| `Kuwahara` with radius 3 | 130 |
| `Shadow` | 170 |
| `LocalContrast` with radius 10 | 210 |
| `Charcoal` | 240 |
| `Magnify` of 960 × 540 pixels | 16 to 76 |
| `GuidedFilter`, for each radius | 150 to 380 |
| `AdaptiveBlur` with sigma 1 | 280 |
| `Vignette` with sigma 10 | 285 |
| `BilateralBlur` with 7 × 7 pixels | 270 |
| `Enhance` | 330 |
| `Despeckle`, `Paint` with radius 10 | 440 |
| `SelectiveBlur` with sigma 1 | 660 |
| `Sketch` | 1200 |

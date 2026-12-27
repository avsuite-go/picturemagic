# Technical details of `morphology`

This package calculates each pixel from the pixels around it. A kernel selects these pixels, and has a value for each of them.

## Parts

- `ParseKernels` reads the text of a kernel, such as `3x1:1,2,1`, `Gaussian:0x2` or `Disk:3;Plus:2`. It does not read files. The
  option of the command line does this, because the security rules can prevent it.
- `Apply` does a method, such as `Dilate` or `Open`, with one or more kernels.
- `Blur`, `GaussianBlur`, `Sharpen`, `Unsharp`, `Edge` and `Emboss` make their own kernels and use `Apply`.

## Methods

The table `recipes` contains the stages of each method. For example, `Open` is `erode` and then `dilate`. Each stage has a `primitive`,
which does one pass over the image. To add a method, add a line to this table. Write a new primitive only for a new calculation.

A primitive makes a worker for each goroutine. A worker keeps its own memory, and calculates blocks of rows. The type `feed` keeps the
rows that the kernel needs, thus the worker prepares each row only once.

If there is more than one kernel, each kernel uses the result of the kernel before it. If the option `Compose` has a method, each kernel
uses the original image, and `composite.Draw` puts the results together.

`Distance` and `Voronoi` are different. Each pixel uses the new values of the pixels before it, thus only one goroutine does the work.

## Calculations

- **Convolution**: The functions in `magick/rows` of the repository `kernels` add the rows. They have versions with vectors and in assembly. The sequence of the additions is the
  same as in ImageMagick, because a different sequence changes the last bits. If the image has an alpha channel, each weight is multiplied by alpha.
- **Dilate and erode**: The method of ImageMagick finds the groups of adjacent values in each row of the kernel. A table contains the
  smallest samples for 1, 2, 4, 8 and more adjacent pixels. Two entries of the table give the result for a group with any length. The
  table contains integers with the same order as the samples. The comparison of integers is 1.5 times as fast.
- **Dilate** finds the smallest value in the opposite order, thus the two methods use the same code.

The function `exp` is necessary because `math.Exp` can have an error in the last bit, and the kernels are then different.

## Results

All kernels and methods give the same samples as ImageMagick, bit for bit. The tests compare images with and without alpha, gray images
and color images, with different channels and virtual pixels.

These rules are the same as in ImageMagick, but are not obvious:

- `Erode` always includes the pixel itself. `Dilate` gives black if the kernel does not select a pixel.
- The settings `convolve:bias` and `convolve:scale` also change `-blur`, `-sharpen` and the other effects.
- `Voronoi` gives an alpha channel to an image without one. Its values are the brightness of the image.
- `-convolve` changes only the first kernel of a list in such a way that the sum of its values is 1.

ImageMagick permits a kernel of any size. This package permits 2²⁶ values.

## Measured speed

These are the times for one color image with 1920×1080 pixels, on a cloud computer with 4 processors. Go used all processors and the
assembly. The C program of the tests has no OpenMP, and used one.

| Operation | Go | C |
|---|---|---|
| `Convolve Blur:0x2` | 8 ms | 100 ms |
| `Convolve Gaussian:0x2` | 30 ms | 928 ms |
| `Convolve Laplacian:0` | 7 ms | 75 ms |
| `Dilate Square:1` | 11 ms | 38 ms |
| `Erode Disk:7` | 25 ms | 63 ms |
| `Erode Disk:30` | 77 ms | 175 ms |
| `DilateIntensity Disk:3` | 34 ms | 853 ms |
| `HitAndMiss Edges` | 94 ms | 466 ms |
| `Distance Euclidean` | 91 ms | 123 ms |
| `IterativeDistance Euclidean` | 12 ms | 79 ms |

Run the benchmarks with `go test -run '^$' -bench . ./morphology`.

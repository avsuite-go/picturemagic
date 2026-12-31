# Reader for Lottie animations

This package reads dotLottie files. A dotLottie file is a ZIP archive with one or more Lottie animations, and with their pictures and fonts. As in
ImageMagick, the library ThorVG draws the images. The names of the files must end with `.lottie`, or the format must be given, such as
`lottie:file.zip`.

## Structure

| Part | Function |
| --- | --- |
| `archive.go` | Finds the animation, and puts its pictures and fonts into its text |
| `lottie.go` | Calculates the size, the number and the times of the images |
| `../internal/thorvg` | ThorVG 1.1.4 as a WebAssembly module. The module `wazero`, which is plain Go, runs it. |

## Security

- The reader removes all addresses of files from the text. A picture or a font can only come from the archive or from the text itself.
- The readers of PictureMagic decode the pictures. ThorVG gets only PNG files that the program made.
- The reader removes scripts, unless `lottie:expressions` permits them. An animation with scripts can use not more than 5 minutes.
- Each animation has its own memory of not more than 1 GiB, and no access to files or to the network.

## Settings

| Setting | Effect |
| --- | --- |
| `lottie:animation` | The name of the animation in the archive. The usual animation is that in the list of the archive. |
| `lottie:fps` | The largest number of images for each second. The time of the animation does not change. |
| `lottie:expressions` | `true` permits the scripts in the animation |
| `size` | The largest size of the images. The proportions do not change. |

## Speed

The program compiles the module at the first animation. This takes approximately 0.5 seconds. An animation with 30 images of 800 x 500 pixels takes 0.15 seconds.

## Tests

The tests compare the position of a shape in each image with the calculated position. No comparison with ImageMagick was made, because the
reference program does not contain ThorVG.

## Update the module

`thorvg.wasm` and `LICENSES.txt` are the files in the directory `thorvg` of the module `github.com/ggstaxx/gglottie`, version
v0.0.0-20261229042733-06c3d477b369. That project has a program `build.sh` which makes the file from the source code of ThorVG. To update the
module, copy the files from a newer version, and change the versions in this file and in the `NOTICE` file.

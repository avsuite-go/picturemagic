# Technical details of `policy`

## Files

`Load` reads the file `policy.xml` in these directories, in this order:

1. The directories in the environment variable `MAGICK_CONFIGURE_PATH`.
2. `/etc/ImageMagick-7` and `/usr/local/etc/ImageMagick-7`.
3. `$XDG_CONFIG_HOME/ImageMagick` and `$HOME/.config/ImageMagick`. These are the files of the user.

The format is the same as that of ImageMagick 7. Thus a computer with rules for ImageMagick has the same rules for this program. An
error in a file stops the program, because the file can have rules that deny an operation.

## Rules

The last rule that agrees has priority. The rules of the computer and the rules of the user must both permit an operation. A value in a
file of the user has no effect if it is less strict than the value of the computer.

| Domain | Effect |
|---|---|
| `coder` | Permits a format. The rule must permit the name of the format, and also the name of its group (`format.Format.Module`). |
| `module` | Permits a group of formats. The program needs the rights `read` and `write` for each operation. |
| `path` | Permits a file. The rule must permit the name of the user, and also the real name without symbolic links. |
| `resource` | Sets the highest value of a limit. For `throttle`, it is the lowest value. |
| `system` | The names `symlink`, `svg`, `filename:literal` and `precision` have an effect. For `svg`, the pattern `external-references` prevents that a drawing reads other files. |
| `cache`, `delegate`, `filter` | No effect. The program has no such parts. |

The name `-` is for the standard input and output. A file with a list of files has the name `@NAME`, and also its usual name.

## Limits

The option `-limit`, the environment variables such as `MAGICK_WIDTH_LIMIT`, and the rules set the limits. `raster.SetGuard` connects
the limits to `raster.New`, thus they are applicable to all images of the program.

| Limit | Effect |
|---|---|
| `width`, `height` | The largest size of an image. |
| `memory`, `map`, `disk` | The samples of an image must be smaller than the largest of these three values. |
| `area` | An image with this number of pixels or more must be smaller than `disk`. |
| `list-length` | A file must have less images than this. |
| `time` | The time from the start of the program, in seconds. The program examines it before each option and for each new image. |
| `thread` | The number of processors. |
| `file`, `throttle` | No effect. |

## Differences from ImageMagick

- ImageMagick puts the samples of a large image into a file. This program always uses the memory. It accepts the same images, but only
  if they are smaller than the memory of the computer. To use less memory, set `memory`, `map` and `disk`.
- The value `unlimited` in a rule is the same as no limit. In ImageMagick, it is 0.
- The usual value of `thread` is the number of processors.
- A rule for a name with `@` is also applicable to lists of files, and not only to fonts.

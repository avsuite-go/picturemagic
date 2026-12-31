# Technical details of `command`

A `Session` has the images, the settings and the streams. `Session.Run` does a full command line. `Session.Do` does one option.

## Order of an option

1. Copy the settings to the images. An operation reads the values of the image, not the settings of the program.
2. Replace the percent escapes in the arguments. For an operation on each image, the escapes use that image.
3. Change the setting (`Handler.Set`).
4. Do the operation that needs no image (`Handler.Run`).
5. Change each image (`Handler.Image`).
6. Change the list of images (`Handler.List`).

The flags of the option in `options.csv` select the steps. An error stops the program with exit code 1. An error in the arguments
gives exit code 11. A warning does not stop the program.

## Add an option

1. Find the group of the option in the package `command/operators`, or add a file for a new group.
2. In `init`, call `command.Register` with the name without its sign. The functions operate for `-` and `+`. `Call.Plus` tells which
   sign the user gave.
3. Use `command.Single` if the operation gives one image for each image. A result together with an error gives a warning.
4. Get values that belong to an image with `Session.Setting`, such as `gravity`, `filter` or `filter:blur`. Get other settings from
   `Session.Settings`. Do not register an option that only changes a setting. The table `pure` has all of them.
   For `-fill`, `-stroke` and `-tile`, the settings also have an image if the argument is a file.
5. Do not change the samples of an image. Copies of an image use the same samples.
6. Add command lines to the comparison. Write them in a new file in `cmd/picmagic`, such as `channels_test.go`. Write the state in the
   ledger.

The options `-extract` and `file[50x50]` call the functions of `-crop` and `-resize`.

## Formats that the session does

Some formats need the images or the settings of the session. Thus they have a name in the package `format`, but no functions there.

| Formats | File | Work |
|---|---|---|
| `MPR`, `MPRI` | `memory.go` | `mpr:name` keeps copies of the images in the memory until the end of the command line. |
| `HISTOGRAM`, `CLIP`, `MASK`, `THUMBNAIL` | `derived.go` | Each makes new pictures from the image, and writes them in the format that the name gives. |
| `HTTP`, `HTTPS`, `FILE` | `remote.go` | They read a file from the internet or by its address. `FTP` is an error, as in ImageMagick on Linux. |

To add a format that makes new pictures, add a line to the table `derivations`.

## Tools

`identify`, `convert`, `mogrify`, `compare`, `composite`, `montage`, `stream` and `conjure` are tools with their own rules. The name of the tool is the
first argument. `command.RegisterTool` adds a tool. `convert` has the usual rules, but it replaces percent escapes only in the options for texts, such as `-set`.

`identify` and `mogrify` work on one file after the other with `Session.files`. All options before the name of a file change its
images. The operations for the full list come after the operations for single images. An error in one file does not stop the work on
the subsequent files.

`mogrify` writes a temporary file in the same directory, and then gives it the name of the old file. Thus an error does not damage
the old file.

`compare` reads all images first, with `Session.Collect`. Parentheses are permitted. The options that change images wait until the next
file, parenthesis or option with the flag `Fire`. As in ImageMagick, an option before the second file changes the first image two times:
before the program reads the second file, and again together with the second image. Use parentheses to prevent this. The tool writes the
result to stderr, because the output file can be stdout. `Tool.ErrorCode` and `ExitError` give the exit codes: 0 for equal images, 1
for different images and 2 for an error.

`composite` puts the first image on the second image. The third image is a mask. It also uses `Session.Collect`, but it does the
operations for the full list first. The options `-blend`, `-dissolve`, `-displace`, `-distort` and `-watermark` select a method and its
numbers. The options `-blur` and `-unsharp` do this too, and they also change the images before the composition.

`montage` makes an overview with the package [montage](../montage/DETAILS.md). The options `-border`, `-frame`, `-shadow` and `-tile`
have a different function for this tool, and `-shadow` has no argument. Between parentheses, they have their usual function.

`stream` writes the samples of each file when it reads the file. Thus an option after a file has no effect on it. The area of `-extract` or
of a name such as `a.png[50x50+10+10]` is a part of the image, and the tool never changes the size of the image. See the
[details of the package](../stream/DETAILS.md).

`conjure` does scripts in an XML language. See the [details of the package](msl/DETAILS.md).

## Scripts

`Session.Script` does the options in a file for the option `-script`. The rules for spaces, quotes and `\` are almost those of a shell. A
comment starts with `#`, or with `:` or `@` in the first column. A script has no output file at its end, thus it uses `-write`. All
arguments after the name of the script have no effect. If the name of the program ends with `script`, its first argument is a script.

## Measurement of a command line

`-bench N` does the command line N times with one processor, then with two processors, and so on. `-concurrent` does the command lines at
the same time. After the time of `-duration`, no command line starts. These options are in `benchmark.go`.

## Security rules and limits

The program calls `Session.UsePolicy` one time at the start. See the [details of the policy](../policy/DETAILS.md). In this package, use
these functions:

- `Session.ReadData` reads a file, and `Session.ReadList` reads a file that the user gives with `@`. Do not use `os.ReadFile`.
- `Session.checkWrite` examines the format and the name of a file before the program writes it.
- `raster.New` returns an error for an image that is larger than the limits. Thus an operation does not have to examine the size.

## Information about an image

The type `facts` collects the information about an image. Two types write it:

- `report` writes the text of `-verbose info:` and of `-identify`.
- `document` writes the formats JSON and YAML. It makes a `notation.Group`, and the package `internal/notation` writes this group in the
  two notations. The type `dialect` has the differences between the two formats.

These settings add information. For JSON and YAML, the names can also start with `json:` and `yaml:`.

| Setting | Information |
|---|---|
| `identify:moments` | The shape of the light, and the perceptual hash |
| `identify:features` | The texture. The value is the distance between two pixels |
| `identify:locate` | The positions of the `maximum` or `minimum` |
| `identify:limit` | The maximum number of these positions |
| `identify:convex-hull` | The outline of the object. Only for the text |

YAML has two differences from JSON that come from errors in ImageMagick. The depth of a channel is that of the subsequent channel. The
reader of the IPTC profile ignores two bytes after an incorrect byte.

## Tables

`options.csv` has all options with their arguments and flags. `names.csv` has the names of values, such as the gravities. A tool makes
the two files from the source code of ImageMagick:

```sh
go run ./internal/tools/options PATH_TO_IMAGEMAGICK_SOURCE
```

## Differences from ImageMagick

- The messages start with `picmagic:` and do not have the position in the C code.
- The information line shows the time since the start of the program. It does not show the time of the processor.
- `-thumbnail` does not write the property `software`, because it has the address of ImageMagick.
- After `-shear`, `%[channels]` does not count the unused alpha channel of ImageMagick.
- The skewness of a symmetrical distribution is 0. ImageMagick can show a very small number, such as 1e-20.
- After an error in one file, `identify` shows the information of the subsequent files. ImageMagick does not show it.
- `mogrify` and `identify` do not permit parentheses.
- `identify` shows the message that `-moments` and `-features` have a replacement. ImageMagick shows it only for
  `magick`.
- With `-verbose`, `mogrify` shows the name of the new file, and not the name of the temporary file.
- `composite` writes no file after an error in the composition. ImageMagick writes the unchanged canvas. Thus `composite -distort` operates in
  the port, but it always gives an error in ImageMagick.
- `-process` has only the operation `analyze`. ImageMagick can also load binary files with other operations.
- The messages of `-bench` do not have the time of the processor.
- An error in a script shows the line, but not the column.
- An unmatched bracket in a percent escape is always an error.

- `clip:out%d.png` writes one file for each image. ImageMagick writes all images to the first file.
- `mask:in.png` gives the exact mask. ImageMagick mixes the mask with the picture, because the mask is still active.
- The program reads addresses of the internet itself. ImageMagick starts the program `curl`. If the server reports an error, the
  message shows it. The limit `memory` is also for the size of the file.
- A file cannot use the address of a different file, such as a picture in an SVG file. Thus a file from a person that you do not know
  cannot read data from your network.
- `mpc:-` is an error, because the format has two files. ImageMagick writes the samples to a file with a strange name.

## Measured speed

`go test ./command -run '^$' -bench .` on a cloud computer with 4 processors:

| Work | Time |
|---|---|
| A text with five percent escapes | 0.4 µs |
| A command line with 9 options, without work on samples | 13 µs |

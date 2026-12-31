# Video reader and writer

ImageMagick starts the program FFmpeg to read and write video files. This package does the same work with
[ffmpeg-go](https://github.com/avsuite-go/ffmpeg), the Go port of FFmpeg, inside the same process.

## How it operates

- **Reader:** `transcode.Job` of ffmpeg-go gets the same arguments that ImageMagick gives to FFmpeg. FFmpeg changes each frame to a PAM
  image. `frames` in `decode.go` reads each image when it arrives. Thus the stream is never fully in memory, and the reader stops when the
  images are larger than the limit.
- **Writer:** `sequence` in `encode.go` makes a PAM image from each picture when FFmpeg needs it. The extension of the file selects the type of the video.
- `components.go` selects the parts of FFmpeg in the program. There are no parts for sound. To read a different type of video, add its
  decoder here.

## Formats

| Formats | Read | Write |
| --- | --- | --- |
| MP4, MOV, MKV, M4V | Yes | MPEG-4 video |
| MPG, MPEG | Yes | MPEG-1 video |
| M2V | Yes | MPEG-2 video |
| WMV | Yes | MPEG-4 video of Microsoft, version 3 |
| FLV | Yes | Sorenson H.263 video |
| WEBM | Yes | No. ffmpeg-go has no encoder for VP8, VP9 or AV1. |
| AVI, 3GP, 3G2 | Yes | No, because ImageMagick also cannot do this. |

The reader examines the contents. Thus the extension can be that of a different video format. The name of the file must select a video format, or the
text before a colon, such as `mp4:-`. This is also so in ImageMagick.

The usual FFmpeg writes H.264 video in MP4 files if it contains x264, which has the GPL. This package must not contain it, and then FFmpeg
selects MPEG-4 video.

APNG is in the package `format/png` of the main module.

## Settings

| Setting | Effect |
| --- | --- |
| `video:pixel-format` | The arrangement of the samples in FFmpeg, such as `gray` or `yuv444p`. |
| `video:vsync` | How FFmpeg makes a constant frame rate when it reads a file: `cfr`, `vfr`, `passthrough` or `auto`. |

`video.mp4[10-19]` reads only these frames, and FFmpeg stops after the last one. Use a selection for long videos. All frames of a long video can
need more memory than the limit, which is an error.

A video that the package writes has 25 frames in a second. Each picture repeats until its time in the animation is complete, and the rounding
errors do not add up. A picture without a time gives one frame.

## Unknown files

- A file cannot open different files or network addresses. Playlists in a video file have no effect.
- The usual limits for the size and the memory of images are applicable.
- 3,600 damaged files caused no crash and no endless loop.

## Differences from ImageMagick

- ImageMagick uses WebP pictures between FFmpeg and its own code if it contains the WebP library. These pictures are not exact. The port always uses
  PAM pictures, as with `-define video:intermediate-format=pam`.
- The colors are those of FFmpeg without assembly language (`-cpuflags 0`). The usual FFmpeg on a computer rounds differently. The
  largest difference in the tests was 3 of 255.
- With a selection such as `video.mp4[3]`, the frame keeps its number 3. ImageMagick gives it the number 0.
- A selection after the last frame gives a different error text.
- FFmpeg refuses to write M4V files if it has no encoder for H.264. The port writes MPEG-4 video.
- The setting `video:intermediate-format` has no effect.

## Tests and comparison with FFmpeg

- `TestDecode` has the hashes of the frames that FFmpeg 9.1 makes from the files in `testdata`.
- With FFmpeg 9.1, ImageMagick and the port gave the same frames for 19 files in all formats, also with the settings above.
- FFmpeg 9.1 could not read one more file, with AV1 video. Its frames were the same as those of FFmpeg 6.1.1 with dav1d.
- The files that the port wrote were equal to those of ImageMagick in each byte. In MKV files, only the random identifiers were different.

## Measured speed

The times are for the full command on a server with four processors. ImageMagick used FFmpeg 9.1 with its assembly language, and PAM pictures. The videos
have 50 frames.

| Work | Port | ImageMagick |
| --- | --- | --- |
| Read 1920×1080 H.264, and make small pictures | 1.3 s | 2.7 s |
| Read 1280×720 VP9, and make small pictures | 0.75 s | 1.3 s |
| Read the first frame of the H.264 video | 0.20 s | 0.23 s |
| Read the first frame of the VP9 video | 0.07 s | 0.07 s |
| Write 25 frames with 1920×1080 pixels to MP4 | 1.3 s | 1.4 s |

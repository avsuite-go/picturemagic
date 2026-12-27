#!/bin/sh
# Copyright 2026 The PictureMagic authors
#
# This script makes the files in testdata with FFmpeg 6.1 and the encoders libaom, libx265 and libx264. Each file has one or more
# small pictures. The tests take the data of the pictures, and make HEIF files from it.
set -eu
cd "$(dirname "$0")/testdata"

# picture writes a file.
#
# Parameters:
#   $1: the name of the file
#   $2: the size
#   $3: the pixel format
#   $4: the range of the samples: pc (full) or tv (limited)
#   $5: the number of pictures
#   $6...: the options of the encoder
picture() {
    name=$1 size=$2 pixels=$3 range=$4 count=$5
    shift 5
    ffmpeg -hide_banner -loglevel error -y -f lavfi -i "nullsrc=s=$size:r=10,format=gbrp,geq=\
r='mod(X*9+Y*5+N*20,256)':g='128+127*sin((X+N*3)*Y/40)':b='255*mod(floor(X/5)+floor(Y/4),2)'" \
        -frames:v "$count" -vf "scale=out_range=$range:out_color_matrix=bt601,format=$pixels" -color_range "$range" \
        -map_metadata -1 -fflags +bitexact -flags:v +bitexact "$@" "$name.mp4"
}

av1="-c:v libaom-av1 -crf 20 -cpu-used 6 -still-picture 1"
picture av1-420 33x21 yuv420p pc 1 $av1
picture av1-420-limited 33x21 yuv420p tv 1 $av1
picture av1-420-wide 34x22 yuv420p pc 1 $av1
picture av1-422 33x21 yuv422p pc 1 $av1
picture av1-422-limited 33x21 yuv422p tv 1 $av1
picture av1-444 33x21 yuv444p pc 1 $av1
picture av1-gray 33x21 gray pc 1 $av1
picture av1-gray-small 17x11 gray pc 1 $av1
picture av1-420-10 33x21 yuv420p10 tv 1 $av1
picture av1-422-10 33x21 yuv422p10 tv 1 $av1
picture av1-444-10 33x21 yuv444p10 pc 1 $av1
picture av1-gray-10 33x21 gray10 pc 1 $av1
picture av1-420-12 33x21 yuv420p12 pc 1 $av1
picture av1-frames 34x22 yuv420p tv 4 -c:v libaom-av1 -crf 30 -cpu-used 6
picture av1-frames-gray 34x22 gray pc 4 -c:v libaom-av1 -crf 30 -cpu-used 6

hevc="-c:v libx265 -tag:v hvc1 -crf 20 -x265-params info=0:log-level=error"
picture hevc-420 50x34 yuv420p pc 1 $hevc
picture hevc-420-limited 50x34 yuv420p tv 1 $hevc
picture hevc-422-10 50x34 yuv422p10 tv 1 $hevc
picture hevc-444 50x34 yuv444p tv 1 $hevc
picture hevc-gray 50x34 gray pc 1 $hevc
picture hevc-420-12 50x34 yuv420p12 tv 1 $hevc
picture hevc-frames 50x34 yuv420p tv 7 $hevc:bframes=2:b-pyramid=0

picture h264-420 50x34 yuv420p tv 1 -c:v libx264 -crf 20
picture h264-frames 50x34 yuv420p tv 5 -c:v libx264 -crf 25 -bf 0

# These pictures are larger. The benchmarks use them as the tiles of an image.
large="-hide_banner -loglevel error -y -f lavfi -i mandelbrot=s=512x512:start_scale=0.01 -frames:v 1 -pix_fmt yuv420p"
exact="-map_metadata -1 -fflags +bitexact -flags:v +bitexact"
ffmpeg $large $av1 $exact large-av1.mp4
ffmpeg $large $hevc $exact large-hevc.mp4

// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// The imports of this file select the parts of FFmpeg in the program: the containers, the video decoders and encoders, and the filters. The
// other parts are not necessary, because the formats of this package have no sound.

package video

import (
	_ "github.com/avsuite-go/ffmpeg/avcodec/av1"
	_ "github.com/avsuite-go/ffmpeg/avcodec/bsf"
	_ "github.com/avsuite-go/ffmpeg/avcodec/cineform"
	_ "github.com/avsuite-go/ffmpeg/avcodec/cinepak"
	_ "github.com/avsuite-go/ffmpeg/avcodec/dav1d"
	_ "github.com/avsuite-go/ffmpeg/avcodec/dirac"
	_ "github.com/avsuite-go/ffmpeg/avcodec/dnxhd"
	_ "github.com/avsuite-go/ffmpeg/avcodec/dv"
	_ "github.com/avsuite-go/ffmpeg/avcodec/ffv1"
	_ "github.com/avsuite-go/ffmpeg/avcodec/gif"
	_ "github.com/avsuite-go/ffmpeg/avcodec/h263"
	_ "github.com/avsuite-go/ffmpeg/avcodec/h264"
	_ "github.com/avsuite-go/ffmpeg/avcodec/hap"
	_ "github.com/avsuite-go/ffmpeg/avcodec/hevc"
	_ "github.com/avsuite-go/ffmpeg/avcodec/huffyuv"
	_ "github.com/avsuite-go/ffmpeg/avcodec/indeo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/jpeg2000"
	_ "github.com/avsuite-go/ffmpeg/avcodec/losslessvideo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/magicyuv"
	_ "github.com/avsuite-go/ffmpeg/avcodec/mjpeg"
	_ "github.com/avsuite-go/ffmpeg/avcodec/mpeg4video"
	_ "github.com/avsuite-go/ffmpeg/avcodec/mpegdec"
	_ "github.com/avsuite-go/ffmpeg/avcodec/mpegenc"
	_ "github.com/avsuite-go/ffmpeg/avcodec/mpegvideo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/msrle"
	_ "github.com/avsuite-go/ffmpeg/avcodec/msvideo1"
	_ "github.com/avsuite-go/ffmpeg/avcodec/packed"
	_ "github.com/avsuite-go/ffmpeg/avcodec/pictureparse"
	_ "github.com/avsuite-go/ffmpeg/avcodec/png"
	_ "github.com/avsuite-go/ffmpeg/avcodec/pnm"
	_ "github.com/avsuite-go/ffmpeg/avcodec/prores"
	_ "github.com/avsuite-go/ffmpeg/avcodec/quicktime"
	_ "github.com/avsuite-go/ffmpeg/avcodec/rawvideo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/realvideo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/rv34"
	_ "github.com/avsuite-go/ffmpeg/avcodec/screen"
	_ "github.com/avsuite-go/ffmpeg/avcodec/snow"
	_ "github.com/avsuite-go/ffmpeg/avcodec/svq1"
	_ "github.com/avsuite-go/ffmpeg/avcodec/svq3"
	_ "github.com/avsuite-go/ffmpeg/avcodec/utvideo"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vc1"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vp3"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vp6"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vp8"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vp9"
	_ "github.com/avsuite-go/ffmpeg/avcodec/vvc"
	_ "github.com/avsuite-go/ffmpeg/avfilter/flow"
	_ "github.com/avsuite-go/ffmpeg/avfilter/picture"
	_ "github.com/avsuite-go/ffmpeg/avfilter/visual"
	_ "github.com/avsuite-go/ffmpeg/avformat/asf"
	_ "github.com/avsuite-go/ffmpeg/avformat/avi"
	_ "github.com/avsuite-go/ffmpeg/avformat/dv"
	_ "github.com/avsuite-go/ffmpeg/avformat/elementary"
	_ "github.com/avsuite-go/ffmpeg/avformat/flv"
	_ "github.com/avsuite-go/ffmpeg/avformat/image2"
	_ "github.com/avsuite-go/ffmpeg/avformat/ivf"
	_ "github.com/avsuite-go/ffmpeg/avformat/matroska"
	_ "github.com/avsuite-go/ffmpeg/avformat/mov"
	_ "github.com/avsuite-go/ffmpeg/avformat/mpegps"
	_ "github.com/avsuite-go/ffmpeg/avformat/mpegts"
	_ "github.com/avsuite-go/ffmpeg/avformat/mxf"
	_ "github.com/avsuite-go/ffmpeg/avformat/nut"
	_ "github.com/avsuite-go/ffmpeg/avformat/ogg"
	_ "github.com/avsuite-go/ffmpeg/avformat/raw"
	_ "github.com/avsuite-go/ffmpeg/avformat/rawvideo"
	_ "github.com/avsuite-go/ffmpeg/avformat/riff"
	_ "github.com/avsuite-go/ffmpeg/avformat/rm"
	_ "github.com/avsuite-go/ffmpeg/avformat/yuv4mpeg"
)

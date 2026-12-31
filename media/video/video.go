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

// Changed: ported to Go from coders/video.c in ImageMagick 7.1.2-39.

// Package video reads and writes video files: 3G2, 3GP, AVI, FLV, M2V, M4V, MKV, MOV, MP4, MPEG, MPG, WEBM and WMV.
//
// ImageMagick starts the program FFmpeg for these formats. This package uses the Go port of FFmpeg, thus no other program is
// necessary. The arguments of FFmpeg are the same.
//
// Only the name of a file or the text before a colon, such as "mp4:-", selects these formats. This is also so in ImageMagick.
package video

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/ffmpeg/avformat"
	"github.com/avsuite-go/ffmpeg/transcode"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pnm" // The format between FFmpeg and this package.
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the names of the files of a job.
const (
	source = "in"
	result = "out"
)

// errFFmpeg tells that FFmpeg could not read or write a file.
var errFFmpeg = errors.New("ffmpeg cannot convert the file")

func init() {
	for _, f := range []*format.Format{
		{Name: "3G2", Description: "Media Container"},
		{Name: "3GP", Description: "Media Container"},
		{Name: "AVI", Description: "Microsoft Audio/Visual Interleaved", MIME: "video/x-msvideo"},
		{Name: "FLV", Description: "Flash Video Stream", Encode: encode},
		{Name: "M2V", Description: "MPEG Video Stream", Encode: encode},
		{Name: "M4V", Description: "Raw MPEG-4 Video", Encode: encode},
		{Name: "MKV", Description: "Multimedia Container", Encode: encode},
		{Name: "MOV", Description: "Apple QuickTime Movie", Encode: encode},
		{Name: "MP4", Description: "MPEG-4 Video Stream", Encode: encode},
		{Name: "MPEG", Description: "MPEG Video Stream", Encode: encode},
		{Name: "MPG", Description: "MPEG Video Stream", Encode: encode},
		{Name: "WEBM", Description: "Open Web Media"},
		{Name: "WMV", Description: "Windows Media Video", Encode: encode},
	} {
		f.Module, f.Decode = "VIDEO", decode
		format.Register(f)
	}
}

// run calls the port of FFmpeg.
//
// Parameters:
//   - in: the source.
//   - out: the destination. Its first error has priority over that of FFmpeg, because it tells the reason.
//   - extension: the extension of the destination, or empty.
//   - options: the arguments before the source, and those between the source and the destination.
func run(in avformat.Resource, out destination, extension string, before, after []string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out.onError(cancel)
	var messages strings.Builder
	name := result + extension
	arguments := append([]string{"-nostdin", "-loglevel", "error"}, before...)
	arguments = append(append(arguments, "-i", transcode.Scheme+source), after...)
	job := transcode.Job{
		Arguments: append(arguments, "-y", transcode.Scheme+name),
		Files:     map[string]avformat.Resource{source: in, name: out},
		Messages:  &messages,
	}
	err := job.Run(ctx)
	if reason := out.failure(); reason != nil {
		return reason
	}
	if text := strings.TrimSpace(messages.String()); err != nil && text != "" {
		err = fmt.Errorf("%w: %s", err, text)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errFFmpeg, err)
	}
	return nil
}

// pixelFormat returns the arguments for the setting "video:pixel-format".
func pixelFormat(defines *raster.Properties) []string {
	if name, ok := defines.Get("video:pixel-format"); ok {
		return []string{"-pix_fmt", name}
	}
	return nil
}

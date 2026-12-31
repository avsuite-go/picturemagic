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

package video

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"

	"github.com/avsuite-go/ffmpeg/avformat"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxHeader is the largest number of bytes that the header of a frame has.
const maxHeader = 1 << 10

// endOfHeader is the last line of the header of a PAM image.
var endOfHeader = []byte("ENDHDR\n")

// decode reads the frames of a video file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	first, options := selection(o)
	options = append(options, pixelFormat(&o.Defines)...)
	out := frames{options: o, reader: format.Find("PAM")}
	in := avformat.NewMemoryResource(s.Next(s.Left()))
	if err := run(in, &out, "", nil, append(append([]string{"-an"}, options...), "-vcodec", "pam", "-f", "rawvideo")); err != nil {
		return nil, err
	}
	if len(out.images) == 0 {
		return nil, fmt.Errorf("%w: no frames", format.ErrCorrupt)
	}
	// The numbers of the images must be the numbers of the frames, and thus small images replace the frames that are not selected.
	skipped := make([]*raster.Image, first)
	for i := range skipped {
		var err error
		if skipped[i], err = o.NewImage(1, 1, raster.SRGB); err != nil {
			return nil, err
		}
	}
	return append(skipped, out.images...), nil
}

// selection returns the number of the first necessary frame, and the arguments that select the frames.
func selection(o *format.DecodeOptions) (first int, arguments []string) {
	first, last, ok := pages.Range(o.Scenes)
	mode, set := o.Defines.Get("video:vsync")
	if ok {
		arguments = append(arguments, "-vframes", strconv.Itoa(last-first+1))
	}
	if first > 0 {
		filter := fmt.Sprintf("select=gte(n\\,%d),setpts=PTS-STARTPTS", first)
		if !set || mode == "auto" || mode == "cfr" {
			// These modes repeat and remove frames to get a constant rate. This must occur before the filter counts the frames.
			filter = "fps=source_fps," + filter
		}
		arguments = append(arguments, "-filter:v", filter)
	}
	if set {
		arguments = append(arguments, "-fps_mode", mode)
	}
	return first, arguments
}

// frames reads the PAM images of a stream when they arrive. Thus, the stream is never fully in memory.
type frames struct {
	avformat.NotSeekable
	sticky
	options *format.DecodeOptions
	reader  *format.Format
	partial []byte // The start of a frame.
	images  []*raster.Image
}

// Read implements [avformat.Resource].
func (*frames) Read([]byte) (int, error) { return 0, errors.ErrUnsupported }

// Close implements [avformat.Resource].
func (*frames) Close() error { return nil }

// Write implements [avformat.Resource].
func (f *frames) Write(p []byte) (int, error) {
	data := p
	if len(f.partial) > 0 {
		f.partial = append(f.partial, p...)
		data = f.partial
	}
	for f.err == nil {
		size, err := frameSize(data)
		if err != nil {
			return 0, f.fail(err)
		}
		if size == 0 || size > len(data) {
			break
		}
		images, err := f.reader.Decode(format.NewSource(data[:size]), f.options)
		if err != nil {
			return 0, f.fail(err)
		}
		f.images = append(f.images, images...)
		data = data[size:]
	}
	f.partial = append(f.partial[:0], data...)
	return len(p), f.err
}

// frameSize returns the number of bytes of a PAM image, or 0 if the header is not complete.
//
// Parameters:
//   - data: the stream from the start of the image.
func frameSize(data []byte) (int, error) {
	header, _, found := bytes.Cut(data[:min(len(data), maxHeader)], endOfHeader)
	if !found {
		if len(data) >= maxHeader {
			return 0, fmt.Errorf("%w: header of a frame", format.ErrCorrupt)
		}
		return 0, nil
	}
	size := 1
	for line := range bytes.Lines(header) {
		name, text, _ := bytes.Cut(bytes.TrimSpace(line), []byte(" "))
		value, _ := strconv.Atoi(string(text))
		switch string(name) {
		case "WIDTH", "HEIGHT", "DEPTH":
			size *= value
		case "MAXVAL":
			if value > 0xff {
				size *= 2
			}
		}
	}
	return len(header) + len(endOfHeader) + size, nil
}

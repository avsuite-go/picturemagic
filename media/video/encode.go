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
	"io"
	"math"
	"strconv"

	"github.com/avsuite-go/ffmpeg/avformat"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// frameRate is the number of frames in a second of each file.
const frameRate = 25

// encode writes a video file. It is the function [format.Format.Encode]. FFmpeg selects the type of the video from the extension.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	in := &sequence{images: images, options: o}
	var out memory
	before := []string{"-f", "pam_pipe", "-framerate", strconv.Itoa(frameRate)}
	after := pixelFormat(&o.Defines)
	if o.Name == "M4V" {
		after = append(after, "-vcodec", "mpeg4") // FFmpeg permits only H.264 here, for which this module has no encoder.
	}
	err := run(in, &out, "."+o.Name, before, after)
	if in.err != nil { // It is the reason for the error of FFmpeg.
		return in.err
	}
	if err != nil {
		return err
	}
	_, err = w.Write(out.data)
	return err
}

// sequence is a stream of PAM images. It writes each image only when FFmpeg reads it.
type sequence struct {
	avformat.NotSeekable
	images    []*raster.Image // The images that are not in the stream yet.
	options   *format.EncodeOptions
	frame     bytes.Buffer // The current image as a file.
	rest      []byte       // The part of the frame that FFmpeg did not read.
	repeat    int          // The number of times that the current image comes again.
	remainder float64      // The part of a frame that the previous images were too short or too long.
	err       error
}

// Read implements [avformat.Resource].
func (s *sequence) Read(p []byte) (int, error) {
	if len(s.rest) == 0 {
		if err := s.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

// Write implements [avformat.Resource].
func (*sequence) Write([]byte) (int, error) { return 0, errors.ErrUnsupported }

// Close implements [avformat.Resource].
func (*sequence) Close() error { return nil }

// next goes to the next frame. After the last frame, the error is [io.EOF].
func (s *sequence) next() error {
	if s.err != nil {
		return s.err
	}
	if s.repeat == 0 {
		if len(s.images) == 0 {
			return io.EOF
		}
		m := s.images[0]
		s.images = s.images[1:]
		s.frame.Reset()
		o := format.EncodeOptions{Selection: s.options.Selection, Defines: s.options.Defines}
		if s.err = format.Encode(&s.frame, []*raster.Image{m}, "PAM", &o); s.err != nil {
			return s.err
		}
		s.repeat = s.count(m)
	}
	s.repeat--
	s.rest = s.frame.Bytes()
	return nil
}

// count returns the number of frames that show an image for its time. The rounding error goes to the next image, and thus it does not
// increase.
func (s *sequence) count(m *raster.Image) int {
	extent := float64(frameRate*float64(m.Animation.Delay)/float64(max(m.Animation.Ticks, 1))) + s.remainder
	repeat := max(math.Floor(extent+0.5), 1)
	s.remainder = max(extent-repeat, -0.5)
	return int(min(repeat, math.MaxInt32))
}

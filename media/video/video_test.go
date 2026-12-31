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

package video_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/media/video"
	"github.com/avsuite-go/picturemagic/raster"
)

// load reads a file of the directory testdata. The files have the test pattern "testsrc2" of FFmpeg.
//
// Parameters:
//   - name: the name of the file.
//   - o: the options, or nil.
func load(t testing.TB, name string, o *format.DecodeOptions) ([]*raster.Image, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return format.Decode(data, strings.TrimPrefix(filepath.Ext(name), "."), o)
}

// hash returns the start of the SHA-256 sum of the images as a sequence of PPM files.
func hash(t testing.TB, images []*raster.Image) string {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, images, "PPM", nil); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))[:16]
}

// TestDecode compares the frames of files with those of the C version of FFmpeg 9.1:
//
//	ffmpeg -cpuflags 0 -i FILE -an -f rawvideo -vcodec ppm - | sha256sum
//
// The option is necessary because the parts of FFmpeg in assembly language round some colors differently.
func TestDecode(t *testing.T) {
	for _, c := range []struct {
		file, want string
		count      int
	}{
		{"h264.mp4", "50e3bfaedba9a401", 5},
		{"hevc.mkv", "399fb9527ee61407", 5},
		{"mpeg1.mpg", "a5458c5743d5e8c2", 12},
		{"mpeg4.avi", "87f411ec07eb0a75", 5},
		{"variable.wmv", "5d197384fcd86232", 5},
		{"vp9.webm", "78790fc41ceb9ecc", 5},
	} {
		images, err := load(t, c.file, nil)
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		if got := hash(t, images); len(images) != c.count || got != c.want {
			t.Errorf("%s: %d frames %s, want %d frames %s", c.file, len(images), got, c.count, c.want)
		}
	}
}

// TestSelection reads some frames. They must be equal to the same frames of the full file, and have the same numbers.
func TestSelection(t *testing.T) {
	for _, c := range []struct {
		file, scenes, mode string
		count              int // The number of images, with the small images for the first frames.
	}{
		{"h264.mp4", "0", "", 1},
		{"h264.mp4", "3", "", 4},
		{"h264.mp4", "4,1-2", "", 5},
		{"h264.mp4", "2-1000", "", 5},
		{"variable.wmv", "3", "", 4},
		{"variable.wmv", "2", "passthrough", 3},
	} {
		o := &format.DecodeOptions{}
		if c.mode != "" {
			o.Defines.Set("video:vsync", c.mode)
		}
		all, err := load(t, c.file, o)
		if err != nil {
			t.Fatal(err)
		}
		o.Scenes = c.scenes
		some, err := load(t, c.file, o)
		if err != nil || len(some) != c.count {
			t.Errorf("%s[%s]: %d images, %v; want %d", c.file, c.scenes, len(some), err, c.count)
			continue
		}
		for i, m := range some {
			if m.Width() > 1 && hash(t, some[i:i+1]) != hash(t, all[i:i+1]) {
				t.Errorf("%s[%s]: image %d is not frame %d", c.file, c.scenes, i, i)
			}
		}
	}
}

// TestSettings selects the pixel format and the times of the frames.
func TestSettings(t *testing.T) {
	o := &format.DecodeOptions{}
	o.Defines.Set("video:pixel-format", "gray")
	o.Defines.Set("video:vsync", "passthrough")
	images, err := load(t, "variable.wmv", o)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 4 || !images[0].Space.IsGray() {
		t.Errorf("%d images, %v; want 4 gray images", len(images), images[0].Space)
	}
}

// TestDecodeErrors reads files that are not correct.
func TestDecodeErrors(t *testing.T) {
	for name, data := range map[string]string{
		"empty":    "",
		"text":     "This is not a video.",
		"playlist": "#EXTM3U\n#EXTINF:1,\ntestdata/h264.mp4\n",
	} {
		if images, err := format.Decode([]byte(data), "MP4", nil); err == nil {
			t.Errorf("%s: %d images, want an error", name, len(images))
		}
	}
	if images, err := load(t, "h264.mp4", &format.DecodeOptions{Scenes: "100"}); err == nil {
		t.Errorf("a frame after the end: %d images, want an error", len(images))
	}
	if _, err := load(t, "h264.mp4", &format.DecodeOptions{Limits: &format.Limits{Memory: 3 * 64 * 48 * 3 * 4}}); !errors.Is(err, format.ErrLimit) {
		t.Errorf("memory for three frames: %v, want %v", err, format.ErrLimit)
	}
}

// colored returns an image with one color.
//
// Parameters:
//   - width: the width in pixels. The height is 48.
//   - color: the samples from 0 to 1.
//   - delay: the time in hundredths of a second.
func colored(t testing.TB, width int, color [3]float32, delay int) *raster.Image {
	t.Helper()
	m, err := raster.New(width, 48, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Pix {
		m.Pix[i] = color[i%3] * raster.Max
	}
	m.Animation.Delay = delay
	return m
}

// TestEncode writes a file with each format, and reads it again. The colors must be almost the same, and each image must stay for its
// time.
func TestEncode(t *testing.T) {
	images := []*raster.Image{
		colored(t, 64, [3]float32{0.8, 0.2, 0.2}, 20), // 5 frames.
		colored(t, 64, [3]float32{0.2, 0.7, 0.3}, 0),  // 1 frame.
		colored(t, 32, [3]float32{0.2, 0.3, 0.8}, 10), // 2.5 frames, less the 0.5 frames that the image before it was too long. FFmpeg makes the image larger.
	}
	order := []int{0, 0, 0, 0, 0, 1, 2, 2}
	for _, name := range []string{"FLV", "M2V", "M4V", "MKV", "MOV", "MP4", "MPEG", "MPG", "WMV"} {
		var b bytes.Buffer
		if err := format.Encode(&b, images, name, nil); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		frames, err := format.Decode(b.Bytes(), name, nil)
		if err != nil || len(frames) != len(order) {
			t.Errorf("%s: %d frames, %v; want %d", name, len(frames), err, len(order))
			continue
		}
		for i, m := range frames {
			if m.Width() != 64 || m.Height() != 48 {
				t.Errorf("%s: frame %d has %d×%d pixels", name, i, m.Width(), m.Height())
				break
			}
			got, want := m.Pix[len(m.Pix)/2:][:3], images[order[i]].Pix[:3]
			for c := range got {
				if math.Abs(float64(got[c]-want[c])) > raster.Max/16 {
					t.Errorf("%s: frame %d has the color %v, want %v", name, i, got, want)
					break
				}
			}
		}
	}
}

// TestEncodeErrors makes sure that the reason for an error is in its text.
func TestEncodeErrors(t *testing.T) {
	images := []*raster.Image{colored(t, 64, [3]float32{}, 0)}
	o := &format.EncodeOptions{}
	o.Defines.Set("video:pixel-format", "none-such")
	var b bytes.Buffer
	if err := format.Encode(&b, images, "MP4", o); err == nil || !strings.Contains(err.Error(), "none-such") {
		t.Errorf("the pixel format is not known: %v", err)
	}
	if err := format.Encode(&b, images, "WEBM", nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("WEBM: %v, want %v", err, format.ErrUnsupported)
	}
}

// BenchmarkDecode reads a file with H.264 video.
func BenchmarkDecode(b *testing.B) {
	for b.Loop() {
		if _, err := load(b, "h264.mp4", nil); err != nil {
			b.Fatal(err)
		}
	}
}

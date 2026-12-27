// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from MagickWand/stream.c and WriteStreamImage in MagickCore/stream.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/stream"
	"github.com/avsuite-go/picturemagic/transform"
)

// streamOptions has the names of the options that the tool permits.
const streamOptions = ` authenticate cache channel colorspace compress concurrent debug define density depth duration extract help identify
 interlace interpolate limit list log map monitor quantize quiet regard-warnings respect-parentheses sampling-factor seed set size
 storage-type synchronize taint transparent-color verbose version virtual-pixel `

// init registers the tool.
func init() {
	command.RegisterTool("stream", &command.Tool{
		Usage: "Usage: picmagic stream [ {option} ... ] {image} ... {output_file}\n\nThe program writes the samples of images as raw bytes. " +
			"The option -map selects the components,\nsuch as rgba, and -storage-type selects the type of the numbers. The option -extract " +
			"selects an area.\n",
		Run: func(s *command.Session, args []string) error {
			t := &streamTool{Session: s}
			return t.run(args)
		},
	})
}

// streamTool is the tool "stream".
type streamTool struct {
	*command.Session
	options stream.Options
	area    string // The geometry from the option -extract.
	data    []byte // The output.
}

// run does the command line.
//
// Parameters:
//   - args: the arguments after the name of the tool.
func (t *streamTool) run(args []string) error {
	last := len(args) - 1
	if last < 1 {
		return errors.New("missing required argument")
	}
	done, err := t.Collect(args[:last], command.Collection{Permitted: optionNames(streamOptions), Own: t.option, Read: t.read,
		ListsFirst: true, Arguments: map[string]int{"-storage-type": 1, "+storage-type": 0}})
	if done || err != nil {
		return err
	}
	if len(t.Images) == 0 {
		return fmt.Errorf("missing an image filename '%s'", args[last-1])
	}
	return t.WriteData(args[last], t.data)
}

// option does the options that only this tool has.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
func (t *streamTool) option(o *command.Option, args []string) (known bool, err error) {
	switch o.Name {
	case "-map":
		t.options.Map = args[0]
	case "-extract":
		if t.area = args[0]; !geometry.IsValid(t.area) {
			return true, fmt.Errorf("invalid argument for option '%s': %s", o.Name, t.area)
		}
	case "-storage-type":
		name, _ := command.MatchName("storage", args[0])
		var correct bool
		if t.options.Storage, correct = stream.ParseStorage(name); !correct {
			return true, fmt.Errorf("unrecognized storage type '%s'", args[0])
		}
	case "+map", "+extract", "+storage-type":
	default:
		return false, nil
	}
	return true, nil
}

// read reads the images of a file and adds their samples to the output. The options after the file have no effect on them.
//
// Parameters:
//   - name: the argument for the file.
func (t *streamTool) read(name string) error {
	images, area, err := t.ReadFull(name)
	if err != nil {
		return err
	}
	if area == "" {
		area = t.area
	}
	e := samples.NewEncoding(&t.Settings.Properties, 0, true)
	t.options.Scale, t.options.Minimum = e.Scale, e.Minimum
	for _, p := range images {
		m, err := cutArea(p.Image, area)
		if err != nil {
			return err
		}
		if m == nil {
			continue
		}
		data, err := stream.Encode(m, t.options)
		if err != nil {
			return err
		}
		t.data = append(t.data, data...)
	}
	t.Images = append(t.Images, images...)
	return nil
}

// cutArea returns the part of an image for the option -extract. The result is nil if this part has no pixels. Without a height, the result
// is the full image. The page of the image has no effect.
//
// Parameters:
//   - m: the image.
//   - area: the geometry.
func cutArea(m *raster.Image, area string) (*raster.Image, error) {
	var r geometry.Rect
	geometry.Absolute(strings.TrimSpace(area), &r)
	if r.Width == 0 || r.Height == 0 {
		return m, nil
	}
	if r.X >= m.Width() || r.Y >= m.Height() || r.X+r.Width <= 0 || r.Y+r.Height <= 0 {
		return nil, nil
	}
	plain := *m
	plain.Page = raster.Page{}
	return transform.Crop(&plain, r.Width, r.Height, r.X, r.Y)
}

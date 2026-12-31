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

// Changed: ported to Go from coders/vid.c, coders/ashlar.c and coders/pdf.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	drawing "github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/montage"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the formats that put many images on a page.
func init() {
	for _, o := range []*command.Overview{
		{Name: "VID", Description: "Visual Image Directory", Read: readDirectory, Write: writeDirectory},
		{Name: "ASHLAR", Description: "Image sequence laid out in continuous irregular courses", Write: writeWall},
		{Name: "POCKETMOD", Module: "PDF", Description: "Pocketmod Personal Organizer", Format: "PDF",
			Read: readBooklet, Write: writeBooklet},
	} {
		command.RegisterOverview(o)
	}
}

// overviewOptions returns the usual settings for an overview, with the colors and the letters of the session.
func overviewOptions(c *command.Call) montage.Options {
	o := montage.Options{Geometry: montage.DefaultGeometry, Gravity: geometry.Center, Background: raster.White, Warn: c.Warn}
	if color := colorOf(c, nil, "background"); color != nil {
		o.Background = *color
	}
	o.Text = c.DrawSettings(nil)
	o.Text.Fill, o.Text.Stroke = raster.Color{Alpha: raster.Max}, raster.Color{}
	return o
}

// overview puts images on one or more pages.
//
// Parameters:
//   - pictures: the images.
//   - o: the settings.
func overview(c *command.Call, pictures []*command.Picture, o montage.Options) ([]*command.Picture, error) {
	tiles := make([]montage.Tile, len(pictures))
	for i, p := range pictures {
		tiles[i] = montage.Tile{Image: p.Image, Name: p.File, Scene: p.Scene, Empty: p.Format == "NULL", Gravity: gravity(c, p),
			Method: composeMethod(c.Setting(p, "compose")), BorderColor: borderColor(c, p), FrameColor: frameColor(c, p),
			Filter: filter(c, p), Compose: composition(c, p), Effects: effectOptions(c, p)}
	}
	pages, err := montage.Make(tiles, o)
	return toPictures(pages, pictures[0].Format), err
}

// toPictures returns pictures for new images.
//
// Parameters:
//   - images: the images.
//   - format: the format that a file gets if its name has no format.
func toPictures(images []*raster.Image, format string) []*command.Picture {
	result := make([]*command.Picture, len(images))
	for i, m := range images {
		result[i] = &command.Picture{Image: m, Format: format, Scene: i}
	}
	return result
}

// directoryLabel is the text below each image of a directory: the name of the file, the size of the image and the size of the file.
const directoryLabel = "%f\n%G\n%b"

// labeled returns copies of the images with the label of a directory.
//
// Parameters:
//   - pictures: the images.
func labeled(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	result := make([]*command.Picture, len(pictures))
	for i, p := range pictures {
		label, err := c.Expand(p, directoryLabel)
		if err != nil {
			return nil, err
		}
		result[i] = p.Clone()
		result[i].Properties.Set("label", label)
	}
	return result, nil
}

// writeDirectory makes an overview of images. It is the function [command.Overview.Write].
func writeDirectory(s *command.Session, pictures []*command.Picture) ([]*command.Picture, error) {
	c := &command.Call{Session: s}
	pictures, err := labeled(c, pictures)
	if err != nil {
		return nil, err
	}
	for _, p := range pictures {
		p.File = p.Source
	}
	return overview(c, pictures, overviewOptions(c))
}

// readDirectory makes an overview of files. A file that the program cannot read is not in the overview. It is the function
// [command.Overview.Read].
func readDirectory(s *command.Session, files []string) ([]*command.Picture, error) {
	c := &command.Call{Session: s}
	size, found := s.Settings.Get("size")
	if !found {
		size = montage.DefaultGeometry
	}
	var pictures []*command.Picture
	for _, file := range files {
		if len(file) > 3 && strings.EqualFold(file[:4], "vid:") || strings.EqualFold(filepath.Ext(file), ".vid") {
			continue
		}
		images, err := s.Read(file)
		c.Warn(err)
		if len(images) > 0 {
			images[0].Bytes = max(images[0].Bytes, images[len(images)-1].Bytes) // One of the two has the size of the file.
			pictures = append(pictures, images[0])
		}
	}
	if len(pictures) == 0 {
		return nil, errors.New("there is no image for the overview")
	}
	pictures, err := labeled(c, pictures)
	if err != nil {
		return nil, err
	}
	for i, p := range pictures {
		r, _, err := geometry.Region(size, p.Width(), p.Height())
		if err != nil {
			return nil, err
		}
		m, err := transform.Thumbnail(p.Image, r.Width, r.Height, filter(c, p))
		if err != nil {
			return nil, err
		}
		pictures[i] = p.With(m)
	}
	return overview(c, pictures, overviewOptions(c))
}

// writeWall puts images on a page without a regular pattern, as the stones of a wall. It is the function [command.Overview.Write].
func writeWall(s *command.Session, pictures []*command.Picture) ([]*command.Picture, error) {
	c := &command.Call{Session: s}
	first := pictures[0]
	o := montage.WallOptions{Size: s.Settings.Text("extract"), Method: composeMethod(c.Setting(first, "compose")),
		Filter: filter(c, first), Compose: composition(c, first), Background: overviewOptions(c).Background}
	best, _ := s.Settings.Get("ashlar:best-fit")
	o.BestFit = isTrue(best)
	label, isLabeled := s.Settings.Get("label")
	count := len(pictures)
	if text, found := s.Settings.Get("ashlar:tiles"); found {
		count = max(command.ParseInteger(text), 1)
	}
	var pages []*raster.Image
	for start := 0; start < len(pictures); start += count {
		part := pictures[start:min(start+count, len(pictures))]
		if isLabeled {
			o.Finish = func(m *raster.Image, i int, small *raster.Image, x, y float64) (*raster.Image, error) {
				text, err := c.Expand(part[i].With(small), label)
				if err != nil {
					return nil, err
				}
				return drawing.Annotate(m, text, drawing.Point{X: x, Y: y}, c.DrawSettings(nil))
			}
		}
		images := make([]*raster.Image, len(part))
		for i, p := range part {
			images[i] = p.Image
		}
		page, err := montage.Wall(images, o)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return toPictures(pages, first.Format), nil
}

// readBooklet reads the sheets as a usual PDF file. It is the function [command.Overview.Read].
func readBooklet(s *command.Session, files []string) ([]*command.Picture, error) {
	return s.Read("pdf:" + files[0])
}

// bookletOrder has the position of each page of a small book on the sheet of paper. The pages in the first row are upside down, so that
// they are correct after the user folds the sheet.
var bookletOrder = [...]int{1, 2, 3, 4, 0, 7, 6, 5}

// writeBooklet puts eight images on each sheet of paper. It is the function [command.Overview.Write].
func writeBooklet(s *command.Session, pictures []*command.Picture) ([]*command.Picture, error) {
	c := &command.Call{Session: s}
	o := overviewOptions(c)
	o.Geometry, o.Tile, o.Border = "877x1240+0+0", "4x2", 2
	var sheets []*command.Picture
	for len(pictures) > 0 {
		n := min(len(pictures), len(bookletOrder))
		var pages [len(bookletOrder)]*command.Picture
		for i := range pages {
			var m *raster.Image
			var err error
			p := pictures[min(i, n-1)]
			switch {
			case i >= n:
				p = pages[0]
				m, err = p.NewFilled(p.Width(), p.Height(), raster.White)
			case i == 0 || i >= 5:
				if m, err = transform.Quarter(p.Image, 2); err == nil {
					m, err = composite.SetAlpha(m, composite.AlphaRemove, 0)
				}
			default:
				m, err = composite.SetAlpha(p.Image, composite.AlphaRemove, 0)
			}
			if err != nil {
				return nil, fmt.Errorf("page %d: %w", i+1, err)
			}
			pages[i] = p.With(m)
			pages[i].Scene = 0
		}
		var tiles []*command.Picture
		for _, i := range bookletOrder {
			tiles = append(tiles, pages[i])
		}
		sheet, err := overview(c, tiles, o)
		if err != nil {
			return nil, err
		}
		sheets = append(sheets, sheet...)
		pictures = pictures[n:]
	}
	for i, p := range sheets {
		p.Scene = i
	}
	return sheets, nil
}

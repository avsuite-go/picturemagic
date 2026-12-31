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

// Changed: ported to Go from MagickCore/constitute.c, image.c and list.c in ImageMagick 7.1.2-39.

package command

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/mvg"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/policy"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the option -read. An argument that is not an option also uses it.
func init() {
	h := Handler{Run: func(c *Call) error {
		names, err := c.expandFiles(c.Arg())
		if err != nil {
			return err
		}
		for _, name := range names {
			images, err := c.Read(name)
			c.Images = append(c.Images, images...)
			if err != nil {
				return err
			}
		}
		return nil
	}}
	Register("read", h)
	Register("-", h)
}

// Read reads the images of a file. It does not add them to the list of the session.
//
// Parameters:
//   - name: the file argument, such as "png:a.png[0]" or "xc:red". The part "%d" in a name reads one file for each scene.
func (s *Session) Read(name string) ([]*Picture, error) {
	first := max(int(s.Settings.Number("scene", 0)), 0)
	n := splitName(name)
	filled := s.fillName(nil, name, first)
	if filled != name && exists(n.path) {
		filled = name // The part such as "%d" is really in the name of the file.
	}
	if isRemote(name) {
		filled = name // An address can contain a text such as "%20d".
	}
	if filled == name || !isScenes(n.part) {
		return s.readFile(name, filled)
	}
	numbers, err := selectScenes(n.part, math.MaxInt32, 1)
	if err != nil {
		return nil, err
	}
	var images []*Picture
	pattern := strings.TrimSuffix(name, "["+n.part+"]")
	for i := slices.Min(numbers); i <= slices.Max(numbers); i++ {
		file := s.fillName(nil, pattern, i)
		more, err := s.readFile(file, file)
		if err != nil {
			return images, err
		}
		images = append(images, more...)
	}
	return images, nil
}

// ReadFull reads the images of a file argument as [Session.Read] does, but it does not cut an area out of them. The second result is the
// geometry of this area from the name, or an empty text. The argument can be a pattern for several files.
//
// Parameters:
//   - text: the file argument.
func (s *Session) ReadFull(text string) (images []*Picture, area string, err error) {
	if n := splitName(text); n.part != "" && !isScenes(n.part) {
		text, area = strings.TrimSuffix(text, "["+n.part+"]"), n.part
	}
	names, err := s.expandFiles(text)
	if err != nil {
		return nil, "", err
	}
	for _, name := range names {
		more, err := s.Read(name)
		images = append(images, more...)
		if err != nil {
			return images, area, err
		}
	}
	return images, area, nil
}

// readBeside reads a file for [format.DecodeOptions.Beside].
//
// Parameters:
//   - path: the name of the image file.
//   - extension: the extension of the other file, which replaces the extension of the image file.
func (s *Session) readBeside(path, extension string) ([]byte, error) {
	other := strings.TrimSuffix(path, filepath.Ext(path)) + extension
	if err := s.Policy.CheckPath(policy.Read, other); err != nil {
		return nil, err
	}
	if !exists(other) {
		return nil, nil
	}
	return s.ReadData(other)
}

// readFile reads one file.
//
// Parameters:
//   - source: the argument of the user.
//   - name: the argument without special parts such as "%d".
func (s *Session) readFile(source, name string) (_ []*Picture, err error) {
	n := splitName(name)
	f, path, explicit := n.find(name)
	if !explicit && n.prefix != "" && !exists(path) && exists(n.path) {
		path = n.path // The text before the colon is not a format, and it is not a part of the name of the file.
	}
	if explicit && f.Locate != nil && !exists(path) {
		path = cmp.Or(f.Locate(path), path)
	}
	load, kind := s.load, formatName(path)
	if explicit && f.Group() == urlGroup {
		if err := s.Policy.CheckFormat(policy.Read, f.Name, f.Group()); err != nil {
			return nil, err
		}
		if load, path, err = s.address(f.Name, path); err != nil {
			return nil, err
		}
		explicit, kind = false, formatName(remoteName(path))
	}
	settings := s.Settings.Clone()
	if n.part != "" && !isScenes(n.part) { // The readers of raw samples use this setting.
		settings.Set("extract", n.part)
	}
	if settings.newPage != "" { // The size of the pages of a text.
		settings.Set("page", settings.newPage)
	}
	if !s.Policy.PermitsReferences() {
		settings.Set("svg:external-references", "false") // This name has priority over "mvg:external-references".
	}
	if limit := s.limitLetters(settings.Text(maxLetters)); limit != "" {
		settings.Set(maxLetters, limit)
	}
	options := &format.DecodeOptions{Limits: s.limits(), Defines: settings.Properties, Open: s.open, IPTC: s.IPTC,
		Typesetter: s.Typesetter(), Expand: func(text string) (string, error) { return s.expandText(f.Name, text) }}
	if isScenes(n.part) {
		options.Scenes = n.part
	}
	if special := s.special(f, explicit); special != nil {
		if err := s.Policy.CheckFormat(policy.Read, f.Name, f.Group()); err != nil {
			return nil, err
		}
		pictures, err := special(path)
		if err != nil {
			return nil, err
		}
		for _, p := range pictures {
			p.Source, p.File = source, path
		}
		return s.complete(pictures, n, &settings, fileInfo{modified: time.Now()}, false)
	}
	var images []*raster.Image
	info := fileInfo{modified: time.Now()}
	if explicit && f.Generate != nil && (f.Decode == nil || !exists(path)) {
		if err := s.Policy.CheckFormat(policy.Read, f.Name, f.Group()); err != nil {
			return nil, err
		}
		images, err = f.Make(path, options)
	} else {
		var data []byte
		if data, info, err = load(path); err != nil {
			return nil, err
		}
		if !explicit {
			if f, err = format.Detect(data, kind); err != nil || f.PrefixOnly {
				return nil, fmt.Errorf("no decode delegate for this image format '%s': %w", strings.ToUpper(kind), cmp.Or(err, format.ErrUnknown))
			}
		}
		if err := s.Policy.CheckFormat(policy.Read, f.Name, f.Group()); err != nil {
			return nil, err
		}
		options.Beside = func(extension string) ([]byte, error) { return s.readBeside(path, extension) }
		images, err = f.Read(data, options)
	}
	if err != nil {
		return nil, fmt.Errorf("'%s': %w", name, err)
	}
	if err := s.Resources.CheckLength(len(images)); err != nil {
		return nil, fmt.Errorf("'%s': %w", name, err)
	}
	// As in ImageMagick, usually only the last image of a file knows the size of the file.
	pictures := make([]*Picture, len(images))
	for i, m := range images {
		pictures[i] = &Picture{Image: m, Source: source, File: path, Format: f.Name, Scene: i, Mode: info.mode}
		if file := m.File; explicit && f.Generate != nil && file != nil { // A file in the program, such as "rose:".
			pictures[i].Format, pictures[i].Bytes = file.Format, file.Size
		}
		pictures[i].adoptLayer()
		if m.Vectors != "" {
			pictures[i].Artifacts.Set(mvg.Setting, m.Vectors)
			m.Vectors = "" // The setting has priority, and an option can delete it.
		}
	}
	layered := len(pictures) > 1 && pictures[1].Layer != nil // For a file with layers, it is the first image.
	if info.size == 0 || len(pictures) == 0 {                // There is no file.
	} else if layered || f.SizeInFirst {
		pictures[0].Bytes = info.size
	} else {
		pictures[len(pictures)-1].Bytes = info.size
	}
	return s.complete(pictures, n, &settings, info, layered)
}

// complete selects the images that the user wants, and adds the settings to them.
//
// Parameters:
//   - pictures: the images of a file.
//   - n: the parts of the argument.
//   - settings: the settings for the file.
//   - info: the information of the file.
//   - layered: tells that the images are layers.
func (s *Session) complete(pictures []*Picture, n fileName, settings *Settings, info fileInfo, layered bool) (_ []*Picture, err error) {
	if isScenes(n.part) && len(pictures) != 1 {
		if pictures, err = cloneScenes(pictures, n.part, settings.Text("frames:step")); err != nil {
			return nil, err
		}
		for i, p := range pictures {
			if layered { // ImageMagick does not keep the numbers of layers.
				p.Scene = i
			}
		}
	}
	for i := range pictures {
		if pictures[i], err = s.finish(pictures[i], settings, info); err != nil {
			return nil, err
		}
	}
	if s.Verbose() && !s.silent {
		for i, p := range pictures {
			fmt.Fprintln(s.Stderr, s.describe(p, i, len(pictures)))
		}
	}
	return pictures, nil
}

// open reads the images of a file that a different file argument contains, such as "a.png" in "tile:a.png". The setting "size" is not
// for this file.
//
// Parameters:
//   - name: the file argument.
func (s *Session) open(name string) ([]*raster.Image, error) {
	const deepest = 128
	if s.depth >= deepest { // A drawing can contain its own file.
		return nil, fmt.Errorf("'%s': the files contain each other in more than %d levels", name, deepest)
	}
	settings, silent := s.Settings, s.silent
	defer func() { s.Settings, s.silent, s.depth = settings, silent, s.depth-1 }()
	s.Settings, s.silent, s.depth = settings.Clone(), true, s.depth+1
	s.Settings.Delete("size")
	pictures, err := s.Read(name)
	images := make([]*raster.Image, len(pictures))
	for i, p := range pictures {
		images[i] = p.Image
	}
	return images, err
}

// fileInfo has the information of a file. The size is 0 if a format makes the image without a file.
type fileInfo struct {
	size     int64
	mode     fs.FileMode
	modified time.Time
}

// load returns the bytes of a file, and its information. The name "-" is the standard input.
func (s *Session) load(path string) (data []byte, info fileInfo, err error) {
	if path == "-" {
		if err := s.Policy.CheckPath(policy.Read, path); err != nil {
			return nil, info, err
		}
		data, err = io.ReadAll(s.Stdin)
		return data, fileInfo{size: int64(len(data)), modified: time.Now()}, err
	}
	stat, err := os.Stat(path)
	if err == nil {
		data, err = s.ReadData(path)
		info = fileInfo{size: int64(len(data)), mode: stat.Mode(), modified: stat.ModTime()}
	}
	if errors.Is(err, policy.ErrDenied) {
		return nil, info, err
	}
	if err != nil {
		return nil, info, fmt.Errorf("unable to open image '%s': %w", path, reason(err))
	}
	return data, info, nil
}

// reason returns the cause of a file error without the name of the file.
func reason(err error) error {
	if e, found := errors.AsType[*fs.PathError](err); found {
		return e.Err
	}
	return err
}

// finish adds the settings to an image after the program read it.
//
// Parameters:
//   - p: the image.
//   - settings: the settings for the file.
//   - info: the information of the file.
func (s *Session) finish(p *Picture, settings *Settings, info fileInfo) (*Picture, error) {
	p.BaseWidth, p.BaseHeight = p.Width(), p.Height()
	geometry.Absolute(settings.Text("size"), &p.Tile)
	if d, found := settings.Get("depth"); found && info.size == 0 {
		p.Depth = min(max(ParseInteger(d), 1), 64)
	}
	if settings.newPage != "" && p.Layer == nil { // The position of a layer is always from the file.
		setPage(p, settings.newPage)
	}
	if p.Page.Width == 0 {
		p.Page.Width = p.Width()
	}
	if p.Page.Height == 0 {
		p.Page.Height = p.Height()
	}
	if p.Format == "TEXT" && settings.newPage == "" { // The C program does this for unknown reasons.
		p.Page = raster.Page{}
	}
	for _, name := range []string{"caption", "comment", "label"} {
		if v, found := settings.Get(name); found {
			text, err := s.Expand(p, v)
			if err != nil {
				return nil, err
			}
			p.Properties.Set(name, text)
		}
	}
	p, err := s.extract(p, settings.Text("extract"))
	if err != nil {
		return nil, err
	}
	if _, isFixed := filetime.Fixed(); !isFixed { // With a constant time, the files must not depend on the current time.
		stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05-07:00") }
		p.Properties.Set("date:timestamp", stamp(time.Now()))
		p.Properties.Set("date:modify", stamp(info.modified))
		p.Properties.Set("date:create", stamp(info.modified))
	}
	if v, found := settings.Get("delay"); found {
		setDelay(p, v)
	}
	if v, found := settings.Get("dispose"); found {
		setName(&p.Animation.Dispose, "dispose", v)
	}
	return p, nil
}

// extract cuts an area out of a new image, or changes its size. It uses the functions of the options -crop and -resize.
//
// Parameters:
//   - p: the image.
//   - text: the geometry. A geometry with a position cuts an area.
func (s *Session) extract(p *Picture, text string) (*Picture, error) {
	if text == "" {
		return p, nil
	}
	r := geometry.Rect{Width: p.Width(), Height: p.Height()}
	flags := geometry.Absolute(text, &r)
	if r.Width == p.Width() && r.Height == p.Height() {
		return p, nil
	}
	name := "-resize"
	if flags.Has(geometry.HasX | geometry.HasY) {
		name = "-crop"
	}
	return s.Operate(p, name, text)
}

// Operate does the work of an option on an image.
//
// Parameters:
//   - p: the image.
//   - name: the name of the option with its sign.
//   - args: the arguments of the option.
func (s *Session) Operate(p *Picture, name string, args ...string) (*Picture, error) {
	o := FindOption(name)
	h := o.handler()
	if h.Image == nil {
		return nil, fmt.Errorf("the option %s: %w", name, format.ErrUnsupported)
	}
	images, err := h.Image(&Call{Session: s, Option: o, Args: args}, p)
	if err != nil || len(images) == 0 {
		return nil, err
	}
	return images[0], nil
}

// special returns the function that reads the images of a format whose work the session does, or nil for the other formats.
//
// Parameters:
//   - f: the format, or nil.
//   - explicit: tells that the user gave the name of the format before a colon.
func (s *Session) special(f *format.Format, explicit bool) func(name string) ([]*Picture, error) {
	if f == nil || !explicit {
		return nil
	}
	if f.Group() == memoryGroup {
		return s.recall
	}
	if d := derivations[f.Name]; d != nil && d.read != nil {
		return func(name string) ([]*Picture, error) { return d.read(s, name) }
	}
	return nil
}

// rangePattern agrees with one range in a list of scenes.
var rangePattern = regexp.MustCompile(`^[\s,]*(-?\d+)\s*(?:-\s*(-?\d+))?`)

// selectScenes returns the positions for a list of scenes, such as "0,2-4" or "-1". A negative number counts from the end. A range
// can also go down. The last
// position of a range can be outside of the list.
//
// Parameters:
//   - text: the list.
//   - length: the number of images.
//   - step: the difference between two positions of a range.
func selectScenes(text string, length, step int) ([]int, error) {
	var result []int
	position := func(text string) int {
		v, err := strconv.Atoi(text)
		if err != nil || v > length {
			return length
		}
		if v < 0 {
			v += length
		}
		return v
	}
	step = min(max(step, -step, 1), 2*length)
	for strings.Trim(text, " ,") != "" {
		m := rangePattern.FindStringSubmatch(text)
		if m == nil {
			break
		}
		text = text[len(m[0]):]
		first := position(m[1])
		last := first
		if m[2] != "" {
			last = position(m[2])
		}
		if first < 0 || first >= length || max(first-last, last-first)/step >= math.MaxInt16 {
			return nil, fmt.Errorf("invalid image index '%s'", m[1])
		}
		direction := step
		if first > last {
			direction = -step
		}
		for i := first; (last-i)*direction >= 0; i += direction {
			result = append(result, i)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("invalid image index '%s'", text)
	}
	return result, nil
}

// cloneScenes returns copies of some images.
//
// Parameters:
//   - images: the images.
//   - text: the list of scenes.
//   - step: the text with the difference between two positions of a range, or an empty text.
func cloneScenes(images []*Picture, text, step string) ([]*Picture, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("invalid image index '%s'", text)
	}
	positions, err := selectScenes(text, len(images), ParseInteger(step))
	if err != nil {
		return nil, err
	}
	var result []*Picture
	for _, i := range positions {
		if i >= 0 && i < len(images) {
			result = append(result, images[i].Clone())
		}
	}
	return result, nil
}

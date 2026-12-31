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

// Package command has the command line of PictureMagic: the options, their order rules, the settings, and the file names.
//
// A [Session] does the options one after the other. An option can change a setting, change each image, or change the list of the
// images. A package adds an operation with [Register], usually in its init function.
package command

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/policy"
	"github.com/avsuite-go/picturemagic/raster"
)

// Name is the name of the program in its messages.
const Name = "picmagic"

// maxDepth is the maximum number of parentheses that are open at the same time.
const maxDepth = 32

// ErrFailed tells that an option was not successful. The session already showed the reason.
var ErrFailed = errors.New("the command was not successful")

// Picture is one image of a [Session], with the information that is not in the image.
type Picture struct {
	*raster.Image

	Source string      // The argument that the user gave for the file, such as "png:a.png[0]".
	File   string      // The name of the file, without the format and the scene.
	Format string      // The name of the format, such as "PNG".
	Scene  int         // The number of the image in the file.
	Bytes  int64       // The size of the file.
	Mode   fs.FileMode // The permissions of the file. It is 0 if there is no file.

	BaseWidth, BaseHeight int              // The size of the image in the file.
	Selection             raster.Selection // The channels that operations change, from the option -channel.
	Tile                  geometry.Rect    // The size and position from the option -size.
	Tainted               bool             // An operation changed the samples.
	Geometry              string           // The position from the option -geometry, for the composition of images.

	// Attributes has the settings that belong to this image, such as "gravity" and "fuzz". Use [Picture.Setting] to read them.
	Attributes raster.Properties
	// Artifacts has the values from "-set option:…" and from the operations. They are not a part of the file.
	Artifacts raster.Properties
}

// Clone returns a copy with separate information. The copy uses the same samples, because operations do not change them.
func (p *Picture) Clone() *Picture {
	c, m := *p, *p.Image
	m.Metadata = p.Metadata.Clone()
	c.Image, c.Attributes, c.Artifacts = &m, p.Attributes.Clone(), p.Artifacts.Clone()
	return &c
}

// With returns a picture with a new image and the information of this picture.
//
// Parameters:
//   - m: the new image.
func (p *Picture) With(m *raster.Image) *Picture {
	c := *p
	c.Image, c.Attributes, c.Artifacts = m, p.Attributes.Clone(), p.Artifacts.Clone()
	c.Tainted = c.Tainted || m != p.Image
	return &c
}

// Session has the images and the settings while the program does the options.
type Session struct {
	Images   []*Picture
	Settings Settings

	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Policy         *policy.Policy    // The security rules. The value nil permits everything.
	Resources      *policy.Resources // The largest images that the program accepts.
	IPTC           []byte            // The profile for a file that [Session.Read] reads with the format APP1JPEG. It is usually nil.

	typesetter draw.Typesetter // Refer to [Session.Typesetter].
	escapes    bool            // Percent escapes in the arguments of all options have an effect.
	quiet      bool            // Do not show warnings.
	silent     bool            // The option -verbose does not show a line for each file that the program reads.
	depth      int             // The number of files that contain the file that the program reads now.
	ping       bool            // The user wants only the information of the images.
	lists      [][]*Picture    // The lists outside of the open parentheses.
	settings   []Settings      // The settings outside of the open braces and parentheses.
	registry   raster.Properties
	memory     map[string][]*Picture // The images from "mpr:", by name in small letters.
	start      time.Time
	failure    error // The problem in an expression in a percent escape. The program stops after the option.
}

// NewSession returns a session without images.
//
// Parameters:
//   - stdin, stdout, stderr: the streams of the program. Stdout gets text and images, and stderr gets the messages.
func NewSession(stdin io.Reader, stdout, stderr io.Writer) *Session {
	return &Session{Stdin: stdin, Stdout: stdout, Stderr: stderr, Resources: policy.NewResources(nil), escapes: true,
		start: time.Now()}
}

// KeepEscapes makes the percent escapes in the arguments of most options have no effect. A tool that replaces the escapes itself, or
// that does not have them, uses this function.
func (s *Session) KeepEscapes() { s.escapes = false }

// Warn shows a message about a problem that does not stop the program. The option -quiet prevents these messages.
func (s *Session) Warn(err error) {
	if err != nil && !s.quiet {
		s.show(err)
	}
}

// fail keeps a problem that stops the program after the current option. If there is a problem before this one, fail shows that one.
func (s *Session) fail(err error) {
	if s.failure != nil {
		s.show(s.failure)
	}
	s.failure = err
}

// show writes a message to the user.
func (s *Session) show(err error) { fmt.Fprintf(s.Stderr, "%s: %v\n", Name, err) }

// Precision returns the number of digits for numbers in texts.
func (s *Session) Precision() int {
	if n := int(s.Settings.Number("precision", 0)); n > 0 {
		return n
	}
	text, _ := s.registry.Get("precision")
	for _, usual := range []string{text, os.Getenv("MAGICK_PRECISION"), s.policyValue("precision")} {
		if usual != "" {
			if n := ParseInteger(usual); n > 0 {
				return n
			}
			break
		}
	}
	return 6
}

// Verbose tells if the user wants more information.
func (s *Session) Verbose() bool { return s.Settings.Is("verbose") }

// first returns the first image, or nil.
func (s *Session) first() *Picture {
	if len(s.Images) == 0 {
		return nil
	}
	return s.Images[0]
}

// Setting returns a setting of an image. The second result tells if there is a value. The order of priority is: a value from
// "-set option:…", a value that belongs to the image, and a setting of the session.
//
// Parameters:
//   - p: the image, or nil.
//   - name: the name, such as "gravity" or "filter:blur".
func (s *Session) Setting(p *Picture, name string) (string, bool) {
	if p != nil {
		for _, t := range []*raster.Properties{&p.Artifacts, &p.Attributes} {
			if v, found := t.Get(name); found {
				return v, true
			}
		}
	}
	return s.Settings.Get(name)
}

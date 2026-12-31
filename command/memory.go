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

// Changed: ported to Go from coders/mpr.c in ImageMagick 7.1.2-39.

package command

import (
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/policy"
)

// memoryGroup is the name of the format that keeps images in the memory, such as in "-write mpr:a +delete mpr:a". MPRI is the same.
const memoryGroup = "MPR"

// errNoName tells that the argument has no name for the images.
var errNoName = errors.New("missing an image filename")

func init() {
	for _, name := range []string{memoryGroup, "MPRI"} {
		// The session does the work, because it has the images. Thus the formats have no functions.
		format.Register(&format.Format{Name: name, Module: memoryGroup, Description: "Magick Persistent Registry", PrefixOnly: true, Hidden: true,
			Outside: "rw"})
	}
}

// remember keeps copies of images until the end of the session.
//
// Parameters:
//   - name: the name. Capital and small letters are the same.
//   - images: the images. They replace older images with the same name.
func (s *Session) remember(name string, images []*Picture) error {
	if err := s.Policy.CheckFormat(policy.Write, memoryGroup, memoryGroup); err != nil {
		return err
	}
	if name == "" {
		return errNoName
	}
	if s.memory == nil {
		s.memory = map[string][]*Picture{}
	}
	s.memory[strings.ToLower(name)] = clones(images)
	return nil
}

// recall returns copies of the images with a name.
//
// Parameters:
//   - name: the name.
func (s *Session) recall(name string) ([]*Picture, error) {
	if name == "" {
		return nil, errNoName
	}
	images := s.memory[strings.ToLower(name)]
	if images == nil {
		return nil, fmt.Errorf("unable to open file '%s'", name)
	}
	result := clones(images)
	for i, p := range result {
		p.Scene = i
	}
	return result, nil
}

// clones returns copies of images. The copies use the same samples.
func clones(images []*Picture) []*Picture {
	result := make([]*Picture, len(images))
	for i, p := range images {
		result[i] = p.Clone()
	}
	return result
}

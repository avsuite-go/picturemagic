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

package strimg_test

import (
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/strimg" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	suite := formattest.Suite{Writers: []string{"STRIMG"}}
	suite.Encode(t)
}

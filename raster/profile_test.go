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

package raster

import (
	"bytes"
	"testing"
)

// TestSetProperty makes sure that the special names change the fields, and that the other names become properties.
func TestSetProperty(t *testing.T) {
	m := Metadata{Animation: Animation{Ticks: 100}}
	for _, p := range [][2]string{
		{"Density", "30x40"}, {"units", "pixelspercentimeter"}, {"delay", "7x50"}, {"Dispose", "previous"}, {"loop", "3"}, {"gamma", "0.6"},
		{"intent", "saturation"}, {"width", "5"}, {"page", "1x1"}, {"x", "short"}, {"Comment", "text"}, {"delay", "9>"}, {"loop", "-1e99"},
		{"units", "wrong"},
	} {
		m.SetProperty(p[0], p[1])
	}
	if m.Resolution != (Resolution{30, 40, PixelsPerCentimeter}) || m.Gamma != 0.6 || m.Intent != Saturation {
		t.Errorf("the metadata is %+v", m)
	}
	if m.Animation != (Animation{Delay: 7, Ticks: 50, Dispose: DisposePrevious}) {
		t.Errorf("the animation is %+v", m.Animation)
	}
	if comment, _ := m.Properties.Get("comment"); comment != "text" || m.Properties.Len() != 1 {
		t.Errorf("the properties are %+v", m.Properties)
	}
}

// TestSetProfile makes sure that the function corrects the usual errors, and that it finds the parts of a profile of Photoshop.
func TestSetProfile(t *testing.T) {
	var m Metadata
	m.SetProfile("ICC", nil)
	m.SetProfile("XMP", []byte("<x/>"+xmpEnd+"other data"))
	m.SetProfile("APP1", []byte("MM\x00*"))
	resolution := "8BIM\x03\xed\x00\x00\x00\x00\x00\x10\x00\x48\x00\x00\x00\x01\x00\x00\x00\x60\x00\x00\x00\x01\x00\x00"
	m.SetProfile("8bim", []byte(resolution+"8BIM\x04\x04\x01a\x00\x00\x00\x03abc\x00"+"8BIM\x04\x0f\x00\x00\x00\x00\x00\x09short"))
	if m.Resolution != (Resolution{72, 96, PixelsPerInch}) || m.Profiles.Len() != 4 {
		t.Errorf("the resolution is %v and there are %d profiles", m.Resolution, m.Profiles.Len())
	}
	for name, want := range map[string]string{"xmp": "<x/>" + xmpEnd, "exif": exifPrefix + "MM\x00*", "iptc": "abc"} {
		if got, _ := m.Profiles.Get(name); !bytes.Equal(got, []byte(want)) {
			t.Errorf("the profile %s is %q", name, got)
		}
	}
}

// TestPhotoshopCopy makes sure that the copy of a profile in a profile of Photoshop changes together with the profile.
func TestPhotoshopCopy(t *testing.T) {
	const start, end = "8BIM\x03\xe9\x00\x00\x00\x00\x00\x02ab", "8BIM\x04\x24\x00\x00\x00\x00\x00\x03<x>\x00"
	const head = "8BIM\x04\x0f\x00\x00\x00\x00\x00"
	for name, c := range map[string]struct{ data, want string }{
		"even":   {"new one!", start + head + "\x08new one!" + end},
		"odd":    {"new", start + head + "\x03new\x00" + end},
		"remove": {"", start + end},
	} {
		var m Metadata
		m.SetProfile("8bim", []byte(start+head+"\x05first\x00"+end))
		if c.data == "" {
			m.RemoveProfile("icc")
		} else {
			m.SetProfile("icc", []byte(c.data))
		}
		if got, _ := m.Profiles.Get("8bim"); string(got) != c.want {
			t.Errorf("%s: %q, not %q", name, got, c.want)
		}
		if got, _ := m.Profiles.Get("icc"); string(got) != c.data {
			t.Errorf("%s: the profile is %q", name, got)
		}
	}
	// The part has no copy to change, or it is damaged.
	for _, block := range []string{start, start + head + "\x09short"} {
		var m Metadata
		m.SetProfile("8bim", []byte(block))
		m.SetProfile("icc", []byte("new"))
		if got, _ := m.Profiles.Get("8bim"); string(got) != block {
			t.Errorf("%q changed to %q", block, got)
		}
	}
}

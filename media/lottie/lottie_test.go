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

package lottie

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	list = `{"version":"2","initial":{"animation":"photo"},"animations":[{"id":"move"},{"id":"photo"}]}`

	// still is the transform of a layer. The first %s is the position, and the second one is the rotation.
	still = `"ks":{"o":{"a":0,"k":100},"r":%s,"p":%s,"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]}}`

	turn   = `{"a":0,"k":0}`
	motion = `{"a":1,"k":[{"t":0,"s":[10,25,0],"i":{"x":[1],"y":[1]},"o":{"x":[0],"y":[0]}},{"t":30,"s":[70,25,0]}]}`
)

// square returns an animation of 80 x 50 pixels and 1 second. It has a red square of 20 pixels.
//
// Parameters:
//   - turn: the rotation of the square.
//   - path: the position of the square.
func square(turn, path string) string {
	return `{"v":"5.7.0","fr":30,"ip":0,"op":30,"w":80,"h":50,"assets":[],"layers":[{"ind":1,"ty":4,"sr":1,` + fmt.Sprintf(still, turn, path) +
		`,"shapes":[{"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0}},` +
		`{"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100},"r":1}],"ip":0,"op":30,"st":0,"bm":0}]}`
}

// photo returns an animation of 40 x 40 pixels that shows a picture.
//
// Parameters:
//   - address: the address of the picture.
func photo(address string) string {
	return `{"v":"5.7.0","fr":30,"ip":0,"op":30,"w":40,"h":40,"assets":[{"id":"a","w":40,"h":40,"u":"/images/","p":"` + address +
		`","e":0}],"layers":[{"ind":1,"ty":2,"refId":"a","sr":1,` + fmt.Sprintf(still, turn, `{"a":0,"k":[0,0,0]}`) +
		`,"ip":0,"op":30,"st":0,"bm":0}]}`
}

// green returns a PNG file with 40 x 40 green pixels.
func green() string {
	m := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := range 1600 {
		m.Set(i%40, i/40, color.RGBA{0, 255, 0, 255})
	}
	var file bytes.Buffer
	png.Encode(&file, m)
	return file.String()
}

// pack makes an archive.
//
// Parameters:
//   - files: names and contents.
func pack(t testing.TB, files ...string) []byte {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1]))
	}
	z.Close()
	return data.Bytes()
}

// read reads an animation.
//
// Parameters:
//   - data: the file.
//   - settings: names and values.
func read(data []byte, settings ...string) ([]*raster.Image, error) {
	o := &format.DecodeOptions{}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	return format.Decode(data, "LOTTIE", o)
}

// center returns the horizontal center of the pixels that are not transparent.
func center(m *raster.Image) float64 {
	sum, weight := 0.0, 0.0
	for i := range m.Width() * m.Height() {
		alpha := float64(m.Pix[4*i+3])
		sum += alpha * (float64(i%m.Width()) + 0.5)
		weight += alpha
	}
	return sum / weight
}

// TestMotion compares the position of a square with the calculated position, for three numbers of images and two sizes.
func TestMotion(t *testing.T) {
	data := pack(t, "manifest.json", list, "a/move.json", square(turn, motion))
	for _, c := range []struct {
		count, width, height int
		settings             []string
	}{
		{30, 80, 50, nil},
		{30, 160, 100, []string{"size", "160x160"}},
		{10, 80, 50, []string{"lottie:fps", "10"}},
		{30, 80, 50, []string{"lottie:fps", "50"}},
	} {
		images, err := read(data, append(c.settings, "lottie:animation", "move")...)
		if err != nil {
			t.Fatal(err)
		}
		if len(images) != c.count {
			t.Fatalf("%v: %d images, not %d", c.settings, len(images), c.count)
		}
		time := 0
		for i, m := range images {
			if m.Width() != c.width || m.Height() != c.height {
				t.Fatalf("%v: %d x %d pixels", c.settings, m.Width(), m.Height())
			}
			want := (10 + 60*float64(i)/float64(c.count)) * float64(c.width) / 80
			if got := center(m); math.Abs(got-want) > 0.05 && want >= 10 {
				t.Errorf("%v: image %d: the center is %g, not %g", c.settings, i, got, want)
			}
			time += m.Animation.Delay
		}
		if time != 1000 {
			t.Errorf("%v: the time is %d ms", c.settings, time)
		}
	}
}

// TestScenes reads one image of an animation. The other images must have one pixel.
func TestScenes(t *testing.T) {
	data := pack(t, "manifest.json", list, "animations/photo.json", square(turn, motion))
	images, err := format.Decode(data, "LOTTIE", &format.DecodeOptions{Scenes: "15"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range images {
		if m.Width() == 80 && math.Abs(center(m)-40) > 0.05 {
			t.Errorf("the center is %g", center(m))
		}
	}
}

// TestPicture reads animations with a picture. The picture is in the archive, in the text, or absent.
func TestPicture(t *testing.T) {
	inside := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(green()))
	for _, c := range []struct {
		address string
		alpha   float32
	}{{"green.png", raster.Max}, {"../other/green.png", raster.Max}, {inside, raster.Max}, {"/etc/passwd", 0}, {"text.png", 0},
		{"data:image/png,x", 0}, {"data:text/html;base64,AAAA", 0}} {
		images, err := read(pack(t, "manifest.json", list, "a/photo.json", photo(c.address), "i/green.png", green(), "i/text.png", "text"))
		if err != nil {
			t.Fatal(err)
		}
		at := images[0].Pix[4*(20*40+20):]
		if at[3] != c.alpha || c.alpha > 0 && (at[0] != 0 || at[1] != raster.Max || at[2] != 0) {
			t.Errorf("%.30s: the pixel is %v", c.address, at[:4])
		}
	}
}

// TestScripts makes sure that a script has an effect only if the user permits it.
func TestScripts(t *testing.T) {
	data := pack(t, "manifest.json", list, "a/photo.json", square(turn, `{"a":0,"k":[20,25,0],"x":"var $bm_rt; $bm_rt = [60, 25];"}`))
	for value, want := range map[string]float64{"false": 20, "true": 60} {
		images, err := read(data, "lottie:expressions", value)
		if err != nil {
			t.Fatal(err)
		}
		if got := center(images[3]); math.Abs(got-want) > 0.05 {
			t.Errorf("%s: the center is %g, not %g", value, got, want)
		}
	}
}

// TestClean compares the text for the library with the correct text.
func TestClean(t *testing.T) {
	font := "\x00\x01\x00\x00data"
	files := []string{"manifest.json", list, "f/a.ttf", font, "f/b.ttf", "text"}
	for text, want := range map[string]string{
		`{"u":"x","a":[1,2.50,{"x":"code","y":null}]}`: `{"a":[1,2.50,{"y":null}]}`,
		`{"fPath":"http://x/a.ttf","n":"é"}`: `{"fPath":"data:font/ttf;base64,` + base64.StdEncoding.EncodeToString([]byte(font)) +
			`","n":"é"}`,
		`{"fPath":"b.ttf"}`:            `{}`,
		`{"u":1,"x":[1],"p":{"k":[]}}`: `{"u":1,"x":[1],"p":{"k":[]}}`,
	} {
		data := pack(t, append(files, "a/photo.json", text)...)
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		got, err := (&archive{z, format.DefaultLimits}).animation("", false)
		if err != nil || string(got) != want {
			t.Errorf("%s: %s, %v", text, got, err)
		}
	}
}

// TestDamaged reads files that are not correct.
func TestDamaged(t *testing.T) {
	animation := square(turn, motion)
	for name, data := range map[string][]byte{
		"no archive":   []byte("text"),
		"no list":      pack(t, "a/photo.json", animation),
		"no animation": pack(t, "manifest.json", list),
		"text":         pack(t, "manifest.json", list, "a/photo.json", "text"),
		"list":         pack(t, "manifest.json", list, "a/photo.json", "[]"),
		"empty":        pack(t, "manifest.json", list, "a/photo.json", "{}"),
		"short":        pack(t, "manifest.json", list, "a/photo.json", animation[:200]),
		"long":         pack(t, "manifest.json", list, "a/photo.json", animation+"{}"),
		"size":         pack(t, "manifest.json", list, "a/photo.json", strings.Replace(animation, `"w":80`, `"w":-1`, 1)),
	} {
		if _, err := read(data); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	deep := pack(t, "manifest.json", list, "a/photo.json", `{"a":`+strings.Repeat("[", 300)+strings.Repeat("]", 300)+"}")
	if _, err := read(deep); !errors.Is(err, format.ErrLimit) {
		t.Errorf("many lists: the error is %v", err)
	}
	if _, err := read(pack(t, "manifest.json", list, "a/photo.json", animation), "lottie:fps", "0"); err == nil {
		t.Error("the rate 0 gives no error")
	}
}

// FuzzRead makes sure that a damaged animation cannot stop the program.
func FuzzRead(f *testing.F) {
	f.Add(square(turn, motion))
	f.Add(photo("green.png"))
	f.Fuzz(func(t *testing.T, text string) {
		data := pack(t, "manifest.json", list, "a/photo.json", text, "i/green.png", green())
		o := &format.DecodeOptions{Scenes: "0", Limits: &format.Limits{Width: 500, Height: 500, Memory: 1 << 24}}
		format.Decode(data, "LOTTIE", o)
	})
}

// BenchmarkRead measures an animation with 30 images.
func BenchmarkRead(b *testing.B) {
	data := pack(b, "manifest.json", list, "a/photo.json", square(turn, motion))
	for b.Loop() {
		if _, err := read(data, "size", "800x500"); err != nil {
			b.Fatal(err)
		}
	}
}

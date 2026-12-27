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

package jxl_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"testing"

	codec "github.com/avsuite-go/imagelibs/jxl"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jxl"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the permitted differences between the port and the C program, as a part of the full range.
const (
	exact   = 1e-6       // Floating-point samples can have a different last digit.
	oneByte = 1.01 / 255 // The C library adds a pattern of noise before it rounds a sample to 8 bits.
	oneStep = 1.01 / 65535
	lossy   = 3e-3 // The two libraries round the results of the calculations differently.
)

// file is a test file.
type file struct {
	name      string
	data      []byte
	tolerance float64
}

// picture returns a JPEG XL file with a smooth pattern and some noise.
//
// Parameters:
//   - o: the options for the library. The value 0 for the size selects 45×34 pixels.
//   - durations: the times of the frames, or nothing for a picture.
func picture(t testing.TB, o codec.EncodeOptions, durations ...uint32) []byte {
	t.Helper()
	if o.Width == 0 {
		o.Width, o.Height = 45, 34
	}
	if o.Effort == 0 {
		o.Effort = 3
	}
	var b bytes.Buffer
	e, err := codec.NewEncoder(&b, o)
	if err != nil {
		t.Fatal(err)
	}
	if durations == nil {
		durations = []uint32{0}
	}
	layout := raster.Layout{Depth: 8 * o.Format.Type.Size(), Float: o.Format.Type >= codec.Float16, LittleEndian: true}
	if o.BitsPerSample != 0 {
		layout.Limit = 1<<o.BitsPerSample - 1
	}
	pack := layout.Packer()
	samples := make([]float32, o.Width*o.Height*o.Format.Channels)
	pixels := make([]byte, len(samples)*layout.Size())
	for frame, duration := range durations {
		for i := range samples {
			pixel, component := i/o.Format.Channels, i%o.Format.Channels
			x, y := float64(pixel%o.Width+3*frame), float64(pixel/o.Width)
			samples[i] = float32(0.5+0.4*math.Sin(x/7+float64(component))*math.Cos(y/9)+float64(i*7919%101)/1010) * raster.Max
		}
		if o.Premultiplied {
			for i := range samples {
				if alpha := samples[i|(o.Format.Channels-1)]; i%o.Format.Channels != o.Format.Channels-1 {
					samples[i] *= alpha / raster.Max
				}
			}
		}
		pack(pixels, samples)
		if err := e.WriteFrame(codec.Image{Pixels: pixels, Stride: len(pixels) / o.Height, Duration: duration}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// profile returns the ICC profile that the library makes for a color space.
func profile(t testing.TB, space codec.ColorSpace, channels int) []byte {
	t.Helper()
	d, err := codec.NewDecoder(picture(t, codec.EncodeOptions{Format: codec.PixelFormat{Channels: channels}, Color: space}), codec.DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d.Profile()
}

// custom changes the gamma of a profile, so that JPEG XL must keep the profile.
func custom(icc []byte) []byte {
	icc = bytes.Clone(icc)
	icc[bytes.Index(icc, []byte("para"))+14] += 9
	return icc
}

// files returns correct files of all kinds.
func files(t testing.TB) []file {
	var list []file
	add := func(name string, tolerance float64, o codec.EncodeOptions, durations ...uint32) {
		list = append(list, file{name, picture(t, o, durations...), tolerance})
	}
	kinds := []struct {
		kind codec.SampleType
		bits int
		// These are the permitted differences for files without loss and with loss.
		exact, lossy float64
	}{
		{codec.Uint8, 5, oneByte, oneByte}, {codec.Uint8, 8, 0, oneByte}, {codec.Uint16, 10, oneStep, lossy}, {codec.Uint16, 16, 0, lossy},
		{codec.Float16, 16, exact, lossy}, {codec.Float32, 32, exact, lossy},
	}
	for _, k := range kinds {
		for channels := 1; channels <= 4; channels++ {
			o := codec.EncodeOptions{Format: codec.PixelFormat{Channels: channels, Type: k.kind}, BitsPerSample: k.bits}
			name := fmt.Sprintf("%d channels, type %d, %d bits", channels, k.kind, k.bits)
			add(name, k.exact, o)
			o.Distance = 1
			add(name+", with loss", k.lossy, o)
		}
	}
	const linear = 8
	color := codec.EncodeOptions{Format: codec.PixelFormat{Channels: 3}}
	for _, primaries := range []uint8{1, 9, 11, 12} {
		for _, transfer := range []uint8{1, 4, 8, 13, 16, 17, 18} {
			o := color
			o.Color = codec.ColorSpace{Primaries: primaries, Transfer: transfer}
			add(fmt.Sprintf("primaries %d, transfer %d", primaries, transfer), exact, o)
			// The C program loses the information that a gray picture is linear.
			if o.Format.Channels = 1; primaries == 1 && transfer != linear {
				add(fmt.Sprintf("gray, transfer %d", transfer), exact, o)
			}
		}
	}
	for orientation := range 8 {
		o := color
		o.Orientation = orientation + 1
		add(fmt.Sprint("orientation ", o.Orientation), exact, o)
	}
	for _, channels := range []int{1, 3} {
		for _, kind := range []codec.SampleType{codec.Uint8, codec.Uint16, codec.Float32} {
			o := codec.EncodeOptions{Format: codec.PixelFormat{Channels: channels, Type: kind}}
			o.Color.ICC = custom(profile(t, codec.ColorSpace{Primaries: 1, Transfer: 4}, channels))
			add(fmt.Sprintf("ICC, %d channels, type %d", channels, kind), exact, o)
			if o.Distance = 1; channels == 1 && kind == codec.Float32 {
				continue // The samples are linear. Refer to the comment above.
			}
			add(fmt.Sprintf("ICC, %d channels, type %d, with loss", channels, kind), oneByte, o)
		}
	}
	for _, channels := range []int{2, 4} {
		for kind, tolerance := range map[codec.SampleType]float64{codec.Uint8: oneByte, codec.Uint16: oneStep, codec.Float32: 1e-5} {
			o := codec.EncodeOptions{Format: codec.PixelFormat{Channels: channels, Type: kind}, Premultiplied: true}
			add(fmt.Sprintf("premultiplied, %d channels, type %d", channels, kind), tolerance, o)
		}
		o := codec.EncodeOptions{Format: codec.PixelFormat{Channels: channels}, Animation: &codec.Animation{TicksNumerator: 1000, TicksDenominator: 7, Loops: 3}}
		add(fmt.Sprintf("animation, %d channels", channels), exact, o, 5, 1, 9)
		o.Format.Channels--
		add(fmt.Sprintf("animation, %d channels", channels-1), exact, o, 5, 0, 9, 0)
	}
	o := color
	o.Exif, o.XMP = []byte("MM\x00*\x00\x00\x00\x08\x00\x01\x01\x0e\x00\x02\x00\x00\x00\x04abc\x00\x00\x00\x00\x00"), []byte("<x:xmpmeta xmlns:x='adobe:ns:meta/'></x:xmpmeta>")
	add("metadata", exact, o)
	return list
}

// TestDecodeReference compares the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "JXL"), f.tolerance)
			magick.SameMetadata(t, got[0], f.data, "JXL")
		})
	}
}

// sameFiles lets the C program read a file of the port and a file of the C program, and compares the results.
//
// Parameters:
//   - port, program: the files.
//   - tolerance: the permitted difference of a sample, as a part of the full range.
func sameFiles(t *testing.T, magick reftest.Program, port, program []byte, tolerance float64) {
	t.Helper()
	got, want := magick.Read(t, port, "JXL"), magick.Read(t, program, "JXL")
	if len(got) != len(want) {
		t.Fatalf("%d images, the C program has %d", len(got), len(want))
	}
	for i, w := range want {
		g, worst := got[i], 0.0
		for j := range min(len(g.Pix), len(w.Pix)) {
			worst = max(worst, math.Abs(float64(g.Pix[j]-w.Pix[j]))/raster.Max)
		}
		g.Pix, w.Pix = nil, nil
		if !reflect.DeepEqual(g, w) {
			t.Errorf("image %d: %+v, the C program has %+v", i, g, w)
		}
		if worst > tolerance {
			t.Errorf("image %d: the largest difference is %v", i, worst)
		}
	}
}

// encode writes images with the port and with the C program.
//
// Parameters:
//   - list: the images.
//   - o: the options for the port.
//   - args: the same options for the C program.
func encode(t testing.TB, magick reftest.Program, list []*raster.Image, o *format.EncodeOptions, args ...string) (port, program []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, list, "JXL", o); err != nil {
		t.Fatal(err)
	}
	program, err := magick.TryEncodeList(list, "JXL", args...)
	if err != nil {
		t.Fatalf("the C program: %v", err)
	}
	return b.Bytes(), program
}

// TestEncodeReference compares files without loss with those of the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.RGB, raster.LinearGRAY, raster.CMYK, raster.Lab} {
		for _, more := range [][]raster.Channel{nil, {raster.Alpha}} {
			if space == raster.LinearGRAY && more != nil {
				continue // The C program applies the transfer curve to the samples, but the file says that they are linear.
			}
			for _, depth := range []int{8, 16, 32} {
				if !space.IsSRGBCompatible() && depth != 16 {
					continue // The C program rounds before it changes the color space, and cannot write all floating-point samples.
				}
				t.Run(fmt.Sprintf("%v, %d bits, %d more", space, depth, len(more)), func(t *testing.T) {
					t.Parallel()
					m := reftest.Noise(t, 23, 17, space, more...)
					m.Depth, m.Orientation = depth, raster.Orientation(depth%7)
					port, program := encode(t, magick, []*raster.Image{m}, &format.EncodeOptions{Quality: 100}, "-depth", strconv.Itoa(depth), "-quality", "100")
					sameFiles(t, magick, port, program, exact)
				})
			}
		}
	}
}

// TestProfileReference compares the profiles that the writers put in a file.
func TestProfileReference(t *testing.T) {
	magick := reftest.Find(t)
	exif := "MM\x00*\x00\x00\x00\x08\x00\x01\x01\x0e\x00\x02\x00\x00\x00\x04abc\x00\x00\x00\x00\x00"
	color := custom(profile(t, codec.ColorSpace{Primaries: 1, Transfer: 4}, 3))
	for name, profiles := range map[string][][2]string{
		"none": nil, "Exif": {{"exif", exif}}, "Exif from JPEG": {{"exif", "Exif\x00\x00" + exif}}, "XMP": {{"xmp", "<x/>"}},
		"ICC": {{"icc", string(color)}}, "ICC for gray": {{"icc", string(profile(t, codec.ColorSpace{Primaries: 1, Transfer: 4}, 1))}},
		"no ICC": {{"icc", "text"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := reftest.Noise(t, 9, 8, raster.SRGB)
			m.Depth = 8
			for _, p := range profiles {
				m.Profiles.Set(p[0], []byte(p[1]))
			}
			port, program := encode(t, magick, []*raster.Image{m}, &format.EncodeOptions{Quality: 100}, "-depth", "8", "-quality", "100")
			got, err := format.Decode(port, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			magick.SameMetadata(t, got[0], program, "JXL")
			sameFiles(t, magick, port, program, exact)
		})
	}
}

// TestAnimationReference compares animations with those of the C program.
func TestAnimationReference(t *testing.T) {
	magick := reftest.Find(t)
	type frame struct {
		width, height, x, y int
		alpha               bool
		dispose             raster.Dispose
	}
	const none, background, previous = raster.DisposeNone, raster.DisposeBackground, raster.DisposePrevious
	for name, frames := range map[string][]frame{
		"full":             {{width: 20, height: 18}, {width: 20, height: 18}, {width: 20, height: 18}},
		"parts":            {{width: 20, height: 18}, {width: 7, height: 6, x: 3, y: 4}, {width: 9, height: 9, x: 11, y: 9}},
		"exposed":          {{width: 9, height: 9, x: 2, y: 3}, {width: 20, height: 18}, {width: 5, height: 5}},
		"alpha":            {{20, 18, 0, 0, true, none}, {9, 9, 4, 5, true, none}, {20, 18, 0, 0, true, none}},
		"previous":         {{20, 18, 0, 0, true, none}, {9, 9, 4, 5, true, previous}, {9, 9, 8, 6, true, none}},
		"background":       {{20, 18, 0, 0, true, none}, {9, 9, 4, 5, true, background}, {9, 9, 8, 6, true, none}, {3, 3, 1, 1, false, none}},
		"full background":  {{20, 18, 0, 0, false, background}, {9, 9, 4, 5, false, none}, {20, 18, 0, 0, false, background}, {4, 4, 9, 9, true, none}},
		"previous exposed": {{20, 18, 0, 0, false, previous}, {9, 9, 4, 5, false, previous}, {6, 6, 9, 9, false, none}},
		"outside":          {{20, 18, 0, 0, false, none}, {9, 9, -4, -5, true, background}, {9, 9, 15, 16, true, none}, {30, 30, -3, -4, true, none}},
	} {
		for _, page := range []int{0, 20} {
			if page == 0 && (frames[0].width < 20 || name == "outside") {
				continue // The C program sets the page of the first image before the writer uses it.
			}
			t.Run(fmt.Sprint(name, page), func(t *testing.T) {
				t.Parallel()
				list := make([]*raster.Image, len(frames))
				for i, f := range frames {
					var more []raster.Channel
					if f.alpha {
						more = []raster.Channel{raster.Alpha}
					}
					m := reftest.Noise(t, f.width, f.height, raster.SRGB, more...)
					m.Depth, m.Page = 16, raster.Page{Width: page, Height: page, X: f.x, Y: f.y}
					m.Animation = raster.Animation{Delay: 3 * i, Ticks: 100 - 40*i, Dispose: f.dispose, Iterations: 2}
					list[i] = m
				}
				port, program := encode(t, magick, list, &format.EncodeOptions{Quality: 100}, "-depth", "16", "-quality", "100")
				sameFiles(t, magick, port, program, 3*oneStep)
			})
		}
	}
}

// TestLossReference compares the effect of the settings with that in the C program: the method, and the loss.
func TestLossReference(t *testing.T) {
	magick := reftest.Find(t)
	images, err := format.Decode(picture(t, codec.EncodeOptions{Width: 200, Height: 150, Format: codec.PixelFormat{Channels: 3}}), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// loss returns the mean difference from the image, and tells if the file has no loss.
	loss := func(t *testing.T, file []byte) (float64, bool) {
		got, err := format.Decode(file, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		info, err := codec.ReadInfo(file)
		if err != nil {
			t.Fatal(err)
		}
		sum := 0.0
		for i, v := range got[0].Pix {
			sum += math.Abs(float64(v - images[0].Pix[i]))
		}
		return sum / float64(len(got[0].Pix)) / raster.Max, info.Lossless
	}
	for _, setting := range [][2]string{
		{}, {"quality", "20"}, {"quality", "90"}, {"quality", "100"}, {"jxl:distance", "0"}, {"jxl:distance", "4"}, {"jxl:distance", "99"},
		{"jxl:quality", "50"}, {"jxl:quality", "100"}, {"jxl:quality", "text"}, {"jxl:effort", "3"}, {"jxl:effort", "50"}, {"jxl:decoding-speed", "2"},
	} {
		t.Run(setting[0]+setting[1], func(t *testing.T) {
			o, args := &format.EncodeOptions{}, []string{}
			switch setting[0] {
			case "":
			case "quality":
				o.Quality, _ = strconv.Atoi(setting[1])
				args = []string{"-quality", setting[1]}
			default:
				o.Defines.Set(setting[0], setting[1])
				args = []string{"-define", setting[0] + "=" + setting[1]}
			}
			port, program := encode(t, magick, images, o, args...)
			got, exactPort := loss(t, port)
			want, exactProgram := loss(t, program)
			if exactPort != exactProgram || got > 1.3*want || got < 0.6*want {
				t.Errorf("without loss: %v, difference %v; the C program has %v, %v", exactPort, got, exactProgram, want)
			}
		})
	}
}

// decodeOne reads a file with one image.
func decodeOne(t testing.TB, file []byte) *raster.Image {
	t.Helper()
	images, err := format.Decode(file, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return images[0]
}

// TestLinearGray makes sure that a linear gray image stays linear. The C program does not do this.
func TestLinearGray(t *testing.T) {
	for _, more := range [][]raster.Channel{nil, {raster.Alpha}} {
		m := reftest.Noise(t, 9, 8, raster.LinearGRAY, more...)
		m.Depth = 32
		m.Properties.Set("quantum:format", "floating-point")
		var file bytes.Buffer
		if err := format.Encode(&file, []*raster.Image{m}, "JXL", &format.EncodeOptions{Quality: 100}); err != nil {
			t.Fatal(err)
		}
		if got := decodeOne(t, file.Bytes()); got.Space != raster.LinearGRAY || got.Gamma != 1 || got.Has(raster.Alpha) != m.Has(raster.Alpha) {
			t.Errorf("the image has the color space %v with the gamma %v", got.Space, got.Gamma)
		} else {
			for i, v := range got.Pix {
				if math.Abs(float64(v-m.Pix[i])) > 0.01 {
					t.Fatalf("the sample %d is %v, not %v", i, v, m.Pix[i])
				}
			}
		}
	}
}

// TestProfileWithTables makes sure that a file with loss gives an error if the library cannot use the color profile.
func TestProfileWithTables(t *testing.T) {
	m := reftest.Noise(t, 9, 8, raster.SRGB)
	icc := custom(profile(t, codec.ColorSpace{Primaries: 1, Transfer: 4}, 3))
	copy(icc[bytes.Index(icc, []byte("rXYZ")):], "none") // The profile is not complete without this tag.
	m.Profiles.Set("icc", icc)
	if err := format.Encode(io.Discard, []*raster.Image{m}, "JXL", nil); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error is %v", err)
	}
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "JXL", &format.EncodeOptions{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	if got, _ := decodeOne(t, file.Bytes()).Profiles.Get("icc"); !bytes.Equal(got, icc) {
		t.Error("the file without loss has a different profile")
	}
}

// damaged returns files that the reader must refuse.
func damaged(t testing.TB) []file {
	data := picture(t, codec.EncodeOptions{Format: codec.PixelFormat{Channels: 3}})
	return []file{
		{"start", data[:2], 0}, {"header", data[:9], 0}, {"half", data[:len(data)/2], 0},
		{"container", []byte("\x00\x00\x00\x0cJXL \r\n\x87\n"), 0}, {"zeros", append([]byte("\xff\x0a"), make([]byte, 200)...), 0},
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged(t) {
		if _, err := format.Decode(f.data, "", nil); !errors.Is(err, format.ErrCorrupt) && !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged(t) {
		if output, err := magick.Try(f.data, "JXL:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// TestLimits makes sure that a caller can limit the memory.
func TestLimits(t *testing.T) {
	data := picture(t, codec.EncodeOptions{Width: 300, Height: 300, Format: codec.PixelFormat{Channels: 3}})
	if _, err := format.Decode(data, "", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 16}}); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(f), damaged(f)...) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Find("JXL").Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "JXL", &format.EncodeOptions{Quality: 100}); err != nil {
			t.Fatal(err)
		}
		if _, err := format.Decode(b.Bytes(), "", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// large returns the files for the measurements. The pictures have two million pixels.
func large(t testing.TB) []file {
	o := codec.EncodeOptions{Width: 1920, Height: 1080, Format: codec.PixelFormat{Channels: 3}}
	exactFile := picture(t, o)
	o.Distance = 1
	return []file{{"without loss", exactFile, 0}, {"with loss", picture(t, o), 0}}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for _, f := range large(b) {
		b.Run(f.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Decode(f.data, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	m := decodeOne(b, large(b)[0].data)
	for _, quality := range []int{90, 100} {
		for _, effort := range []string{"3", "7"} {
			b.Run(fmt.Sprintf("quality %d, effort %s", quality, effort), func(b *testing.B) {
				o := &format.EncodeOptions{Quality: quality}
				o.Defines.Set("jxl:effort", effort)
				for b.Loop() {
					if err := format.Encode(io.Discard, []*raster.Image{m}, "JXL", o); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

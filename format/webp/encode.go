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

// Changed: ported to Go from coders/webp.c in ImageMagick 7.1.2-39.

package webp

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"strings"

	codec "github.com/avsuite-go/imagelibs/webp"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes one picture, or an animation if there are more images. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	first := images[0]
	if first.Width() > maxSize || first.Height() > maxSize {
		return format.ErrLimit
	}
	options, err := encodeOptions(first, o)
	if err != nil {
		return err
	}
	var file []byte
	if len(images) > 1 {
		file, err = encodeAnimation(images, options)
	} else {
		var pixels []byte
		if pixels, err = pack(first); err == nil {
			file, err = codec.EncodeRGBA(pixels, first.Width(), first.Height(), 4*first.Width(), options)
		}
	}
	if err != nil {
		return err
	}
	if file, err = addMetadata(file, first); err != nil {
		return err
	}
	_, err = w.Write(file)
	return err
}

// encodeOptions returns the options for the library.
//
// Parameters:
//   - m: the first image.
//   - o: the options of the caller.
func encodeOptions(m *raster.Image, o *format.EncodeOptions) (*codec.EncodeOptions, error) {
	options := codec.NewEncodeOptions()
	options.Threads = true
	if quality := cmp.Or(o.Quality, m.Quality); quality != 0 {
		options.Quality, options.NearLossless = float32(min(quality, 100)), min(quality, 100)
		options.Lossless = quality >= 100
	}
	if err := setNumbers(options, &o.Defines); err != nil {
		return nil, err
	}
	setSwitches(options, &o.Defines)
	if (options.TargetSize > 0 || options.TargetPSNR > 0) && options.Passes == 1 {
		options.Passes = 6
	}
	return options, nil
}

// setNumbers reads the settings with a number, and refuses the numbers that libwebp does not permit.
//
// Parameters:
//   - options: the options that get the numbers.
//   - defines: the settings.
func setNumbers(options *codec.EncodeOptions, defines *raster.Properties) error {
	psnr, found := defines.Get("webp:target-psnr")
	if found {
		v, _ := number.Parse(psnr)
		options.TargetPSNR = float32(v)
	}
	alphaCompression, filtering, filterType, preprocessing, unused := 1, int(options.AlphaFiltering), 1, 0, 0
	for _, s := range []struct {
		name    string
		to      *int
		largest int
	}{
		{"alpha-compression", &alphaCompression, math.MaxInt32}, {"alpha-filtering", &filtering, math.MaxInt32},
		{"alpha-quality", &options.AlphaQuality, 100}, {"filter-strength", &options.FilterStrength, 100},
		{"filter-sharpness", &options.FilterSharpness, 7}, {"filter-type", &filterType, 1}, {"method", &options.Method, 6},
		{"partitions", &options.Partitions, 3}, {"partition-limit", &options.PartitionLimit, 100}, {"pass", &options.Passes, 10},
		{"preprocessing", &preprocessing, 7}, {"segments", &options.Segments, 4}, {"sns-strength", &options.SpatialNoiseShaping, 100},
		{"target-size", &options.TargetSize, math.MaxInt32},
		// These settings have no effect on the file, but ImageMagick refuses wrong numbers.
		{"show-compressed", &unused, 1}, {"thread-level", &unused, 1},
	} {
		v, found := format.Integer(defines, "webp:"+s.name)
		if !found {
			continue
		}
		if v < 0 || v > s.largest {
			return fmt.Errorf("the setting webp:%s has the number %d, but the largest number is %d: %w", s.name, v, s.largest, format.ErrUnsupported)
		}
		*s.to = v
	}
	options.AlphaUncompressed, options.AlphaFiltering, options.SimpleFilter = alphaCompression == 0, codec.AlphaFiltering(filtering), filterType == 0
	options.SmoothSegments, options.Dithering, options.SharpYUV = preprocessing&1 != 0, preprocessing&2 != 0, preprocessing&4 != 0
	return nil
}

// setSwitches reads the settings that are on or off. Other values have no effect.
//
// Parameters:
//   - options: the options that change.
//   - defines: the settings.
func setSwitches(options *codec.EncodeOptions, defines *raster.Properties) {
	for name, to := range map[string]*bool{
		"lossless": &options.Lossless, "auto-filter": &options.AutoFilter, "emulate-jpeg-size": &options.EmulateJPEGSize,
		"low-memory": &options.LowMemory, "exact": &options.Exact, "use-sharp-yuv": &options.SharpYUV,
	} {
		value, _ := defines.Get("webp:" + name)
		switch strings.ToLower(value) {
		case "true", "1":
			*to = true
		case "false", "0":
			*to = false
		}
	}
}

// pack returns the pixels of an image with the bytes R, G, B and A.
func pack(m *raster.Image) ([]byte, error) {
	if !m.Space.IsSRGBCompatible() {
		var err error
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return nil, err
		}
	}
	stride, n, alpha := 4*m.Width(), len(m.Channels()), m.Offset(raster.Alpha)
	red, green, blue := m.ColorOffsets()
	pixels := make([]byte, stride*m.Height())
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			from, to := m.Row(y), pixels[y*stride:][:stride]
			for ; len(to) >= 4; from, to = from[n:], to[4:] {
				to[0], to[1], to[2], to[3] = raster.To8(from[red]), raster.To8(from[green]), raster.To8(from[blue]), 0xff
				if alpha >= 0 {
					to[3] = raster.To8(from[alpha])
				}
			}
		}
	})
	return pixels, nil
}

// addMetadata adds the profiles and the number of repetitions to a file.
//
// Parameters:
//   - file: the file. The function returns it without a change if there is nothing to add.
//   - m: the first image.
func addMetadata(file []byte, m *raster.Image) ([]byte, error) {
	icc, hasICC := m.Profiles.Get("icc")
	exif, hasEXIF := m.Profiles.Get("exif")
	xmp, hasXMP := m.Profiles.Get("xmp")
	if !hasICC && !hasEXIF && !hasXMP && m.Animation.Iterations == 0 {
		return file, nil
	}
	mux, err := codec.ReadMux(file)
	if err != nil {
		return nil, err
	}
	// If all images are equal, the file has no animation.
	if animation, err := mux.Animation(); err == nil && m.Animation.Iterations > 0 {
		animation.LoopCount = min(m.Animation.Iterations, math.MaxUint16)
		if err := mux.SetAnimation(animation); err != nil {
			return nil, err
		}
	}
	for _, p := range []struct {
		chunk string
		data  []byte
		found bool
	}{{"ICCP", icc, hasICC}, {"EXIF", bytes.TrimPrefix(exif, []byte("Exif\x00\x00")), hasEXIF}, {"XMP ", xmp, hasXMP}} {
		if !p.found {
			continue
		}
		if err := mux.SetChunk(p.chunk, p.data); err != nil {
			return nil, err
		}
	}
	return mux.Assemble()
}

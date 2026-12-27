// Copyright (c) 1988-1997 Sam Leffler
// Copyright (c) 1991-1997 Silicon Graphics, Inc.
// The libtiff notice is in the file NOTICE.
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

// Changed: ported to Go from tif_dirinfo.c and tif_print.c in libtiff 4.5.1.

package tiff

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/raster"
)

// field describes a tag of a directory with information about a photograph.
type field struct {
	name  string
	kind  ifd.Type
	count int // The necessary number of values. The value 0 permits any number.
}

// maxLine is the highest number of characters for a value with its name. ImageMagick reads such a line from a text file.
const maxLine = 4095

// readPhotoTags changes the tags of a directory to properties. The function ignores a damaged directory, because the pixels do not
// need it.
//
// Parameters:
//   - properties: the destination.
//   - p: the image. One of its tags has the position of the directory.
//   - id: the number of this tag.
//   - prefix: the start of the names of the properties.
//   - fields: the known tags.
func readPhotoTags(properties *raster.Properties, p *page, id uint16, prefix string, fields map[uint16]field) {
	offset, ok := p.dir.Find(id).Integer(0)
	if !ok {
		return
	}
	d, err := p.file.Directory(offset)
	if err != nil {
		return
	}
	for i := range d.Tags {
		t := &d.Tags[i]
		f, known := fields[t.ID]
		if !known {
			f = field{fmt.Sprintf("Tag %d", t.ID), t.Type, 0}
		}
		if t.Data == nil || t.Type != f.kind || t.Count == 0 || t.Count < f.count {
			continue
		}
		count := t.Count
		if f.count > 0 {
			count = f.count
		}
		// The line in the text file starts with two spaces, and has a colon and a space after the name.
		text := printed(t, count, prefix == gpsPrefix)
		text = text[:min(len(text), max(0, maxLine-len(f.name)-4))]
		properties.Set(prefix+f.name, strings.TrimSpace(text))
	}
}

// printed returns the values of a tag as text, with commas between them.
//
// Parameters:
//   - t: the tag.
//   - count: the number of values.
//   - precise: uses floating-point numbers with 64 bits, and not 32, for quotients.
func printed(t *ifd.Tag, count int, precise bool) string {
	if t.Type == ifd.ASCII {
		text, _, _ := strings.Cut(string(t.Data[:count]), "\x00")
		text, _, _ = strings.Cut(text, "\n")
		return text
	}
	var out strings.Builder
	for i := range count {
		if out.Len() > maxLine {
			break
		}
		if i > 0 {
			out.WriteByte(',')
		}
		switch t.Type {
		case ifd.Undefined, ifd.IFD, ifd.IFD8:
			v, _ := t.Integer(i)
			out.WriteString("0x" + strconv.FormatUint(v, 16))
		case ifd.Rational, ifd.SRational, ifd.Float, ifd.Double:
			v, _ := t.Real(i)
			if t.Type != ifd.Double && !precise {
				v = float64(float32(v))
			}
			out.WriteString(strconv.FormatFloat(v, 'f', 6, 64))
		case ifd.SByte, ifd.SShort, ifd.SLong, ifd.SLong8:
			v, _ := t.Integer(i)
			out.WriteString(strconv.FormatInt(int64(v), 10))
		default:
			v, _ := t.Integer(i)
			out.WriteString(strconv.FormatUint(v, 10))
		}
	}
	return out.String()
}

// These are the starts of the names of the properties.
const (
	exifPrefix = "exif:"
	gpsPrefix  = "exif:GPS"
)

// exifTags has the tags of the Exif directory.
var exifTags = map[uint16]field{
	33434: {"ExposureTime", ifd.Rational, 1},
	33437: {"FNumber", ifd.Rational, 1},
	34850: {"ExposureProgram", ifd.Short, 1},
	34852: {"SpectralSensitivity", ifd.ASCII, 0},
	34855: {"ISOSpeedRatings", ifd.Short, 0},
	34856: {"OptoelectricConversionFactor", ifd.Undefined, 0},
	34864: {"SensitivityType", ifd.Short, 1},
	34865: {"StandardOutputSensitivity", ifd.Long, 1},
	34866: {"RecommendedExposureIndex", ifd.Long, 1},
	34867: {"ISOSpeed", ifd.Long, 1},
	34868: {"ISOSpeedLatitudeyyy", ifd.Long, 1},
	34869: {"ISOSpeedLatitudezzz", ifd.Long, 1},
	36864: {"ExifVersion", ifd.Undefined, 4},
	36867: {"DateTimeOriginal", ifd.ASCII, 20},
	36868: {"DateTimeDigitized", ifd.ASCII, 20},
	36880: {"OffsetTime", ifd.ASCII, 7},
	36881: {"OffsetTimeOriginal", ifd.ASCII, 7},
	36882: {"OffsetTimeDigitized", ifd.ASCII, 7},
	37121: {"ComponentsConfiguration", ifd.Undefined, 4},
	37122: {"CompressedBitsPerPixel", ifd.Rational, 1},
	37377: {"ShutterSpeedValue", ifd.SRational, 1},
	37378: {"ApertureValue", ifd.Rational, 1},
	37379: {"BrightnessValue", ifd.SRational, 1},
	37380: {"ExposureBiasValue", ifd.SRational, 1},
	37381: {"MaxApertureValue", ifd.Rational, 1},
	37382: {"SubjectDistance", ifd.Rational, 1},
	37383: {"MeteringMode", ifd.Short, 1},
	37384: {"LightSource", ifd.Short, 1},
	37385: {"Flash", ifd.Short, 1},
	37386: {"FocalLength", ifd.Rational, 1},
	37396: {"SubjectArea", ifd.Short, 0},
	37500: {"MakerNote", ifd.Undefined, 0},
	37510: {"UserComment", ifd.Undefined, 0},
	37520: {"SubSecTime", ifd.ASCII, 0},
	37521: {"SubSecTimeOriginal", ifd.ASCII, 0},
	37522: {"SubSecTimeDigitized", ifd.ASCII, 0},
	37888: {"Temperature", ifd.SRational, 1},
	37889: {"Humidity", ifd.Rational, 1},
	37890: {"Pressure", ifd.Rational, 1},
	37891: {"WaterDepth", ifd.SRational, 1},
	37892: {"Acceleration", ifd.Rational, 1},
	37893: {"CameraElevationAngle", ifd.SRational, 1},
	40960: {"FlashpixVersion", ifd.Undefined, 4},
	40961: {"ColorSpace", ifd.Short, 1},
	40962: {"PixelXDimension", ifd.Long, 1},
	40963: {"PixelYDimension", ifd.Long, 1},
	40964: {"RelatedSoundFile", ifd.ASCII, 13},
	41483: {"FlashEnergy", ifd.Rational, 1},
	41484: {"SpatialFrequencyResponse", ifd.Undefined, 0},
	41486: {"FocalPlaneXResolution", ifd.Rational, 1},
	41487: {"FocalPlaneYResolution", ifd.Rational, 1},
	41488: {"FocalPlaneResolutionUnit", ifd.Short, 1},
	41492: {"SubjectLocation", ifd.Short, 2},
	41493: {"ExposureIndex", ifd.Rational, 1},
	41495: {"SensingMethod", ifd.Short, 1},
	41728: {"FileSource", ifd.Undefined, 1},
	41729: {"SceneType", ifd.Undefined, 1},
	41730: {"CFAPattern", ifd.Undefined, 0},
	41985: {"CustomRendered", ifd.Short, 1},
	41986: {"ExposureMode", ifd.Short, 1},
	41987: {"WhiteBalance", ifd.Short, 1},
	41988: {"DigitalZoomRatio", ifd.Rational, 1},
	41989: {"FocalLengthIn35mmFilm", ifd.Short, 1},
	41990: {"SceneCaptureType", ifd.Short, 1},
	41991: {"GainControl", ifd.Rational, 1},
	41992: {"Contrast", ifd.Short, 1},
	41993: {"Saturation", ifd.Short, 1},
	41994: {"Sharpness", ifd.Short, 1},
	41995: {"DeviceSettingDescription", ifd.Undefined, 0},
	41996: {"SubjectDistanceRange", ifd.Short, 1},
	42016: {"ImageUniqueID", ifd.ASCII, 33},
	42032: {"CameraOwnerName", ifd.ASCII, 0},
	42033: {"BodySerialNumber", ifd.ASCII, 0},
	42034: {"LensSpecification", ifd.Rational, 4},
	42035: {"LensMake", ifd.ASCII, 0},
	42036: {"LensModel", ifd.ASCII, 0},
	42037: {"LensSerialNumber", ifd.ASCII, 0},
	42240: {"Gamma", ifd.Rational, 1},
	42080: {"CompositeImage", ifd.Short, 1},
	42081: {"SourceImageNumberOfCompositeImage", ifd.Short, 2},
	42082: {"SourceExposureTimesOfCompositeImage", ifd.Undefined, 0},
}

// gpsTags has the tags of the directory with the position of the camera.
var gpsTags = map[uint16]field{
	0:  {"VersionID", ifd.Byte, 4},
	1:  {"LatitudeRef", ifd.ASCII, 2},
	2:  {"Latitude", ifd.Rational, 3},
	3:  {"LongitudeRef", ifd.ASCII, 2},
	4:  {"Longitude", ifd.Rational, 3},
	5:  {"AltitudeRef", ifd.Byte, 1},
	6:  {"Altitude", ifd.Rational, 1},
	7:  {"TimeStamp", ifd.Rational, 3},
	8:  {"Satellites", ifd.ASCII, 0},
	9:  {"Status", ifd.ASCII, 2},
	10: {"MeasureMode", ifd.ASCII, 2},
	11: {"DOP", ifd.Rational, 1},
	12: {"SpeedRef", ifd.ASCII, 2},
	13: {"Speed", ifd.Rational, 1},
	14: {"TrackRef", ifd.ASCII, 2},
	15: {"Track", ifd.Rational, 1},
	16: {"ImgDirectionRef", ifd.ASCII, 2},
	17: {"ImgDirection", ifd.Rational, 1},
	18: {"MapDatum", ifd.ASCII, 0},
	19: {"DestLatitudeRef", ifd.ASCII, 2},
	20: {"DestLatitude", ifd.Rational, 3},
	21: {"DestLongitudeRef", ifd.ASCII, 2},
	22: {"DestLongitude", ifd.Rational, 3},
	23: {"DestBearingRef", ifd.ASCII, 2},
	24: {"DestBearing", ifd.Rational, 1},
	25: {"DestDistanceRef", ifd.ASCII, 2},
	26: {"DestDistance", ifd.Rational, 1},
	27: {"ProcessingMethod", ifd.Undefined, 0},
	28: {"AreaInformation", ifd.Undefined, 0},
	29: {"DateStamp", ifd.ASCII, 11},
	30: {"Differential", ifd.Short, 1},
	31: {"HorizontalPositioningError", ifd.Rational, 1},
}

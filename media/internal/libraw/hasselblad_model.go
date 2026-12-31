// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from hasselblad_model.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// hasselbladTriggers has the names that a person can select as the trigger of the digital back.
var hasselbladTriggers = []string{
	"ELD", "ELX", "Winder CW", "CW", "Pinhole", "Flash Sync", "SWC", "200 (Mod)", "200", "500 Mech.", "500", "H Series", "H-Series", "H1", "H2", "Black Box",
	"LENSCONTROL S", "LENSCTRL S", "Generic",
}

// hasselbladBacks has the names of the digital backs.
var hasselbladBacks = []string{"CFH", "CFV", "CFII", "CF", "Ixpress"}

// hasselbladSensor describes a sensor of a Hasselblad camera.
type hasselbladSensor struct {
	code     int    // the number of the sensor in the notes, or 0
	coatings []int  // the numbers of the microlens layers
	suffix   string // the part of the name of the camera
	name     string // the name in the table of the color matrices
	sizes    [][2]int
	// The first size in sizes is the size of the complete sensor. The other sizes are the areas
	// that the programs of Adobe and Hasselblad keep.
	minPixels, maxPixels int // the limits for other sizes
}

// hasselbladSensors has the sensors of the Hasselblad cameras. If two entries have the same size,
// the first one is the usual one.
var hasselbladSensors = []hasselbladSensor{
	{code: 4, coatings: []int{0, 1}, suffix: "-16", name: "16-Uncoated", sizes: [][2]int{{4096, 4096}, {4088, 4088}, {4080, 4080}}},
	{suffix: "-20c", sizes: [][2]int{{5568, 3648}}},
	{code: 6, coatings: []int{0, 1}, suffix: "-22", name: "22-Uncoated", sizes: [][2]int{{4096, 5456}, {4088, 5448}, {4080, 5440}}},
	{code: 8, coatings: []int{1}, suffix: "-31", name: "31-Uncoated", sizes: [][2]int{{6542, 4916}, {6504, 4880}, {6496, 4872}}},
	{
		code: 9, coatings: []int{0, 1}, suffix: "-39", name: "39-Uncoated",
		sizes: [][2]int{{7262, 5456}, {7224, 5420}, {7216, 5412}, {7212, 5412}}, minPixels: 7212 * 5412, maxPixels: 7304 * 5478,
	},
	{code: 9, coatings: []int{4}, suffix: "-39", name: "39-Coated"},
	{code: 13, coatings: []int{5}, suffix: "-40", name: "40-Coated5", sizes: [][2]int{{7410, 5586}, {7312, 5486}, {7304, 5478}}},
	{code: 13, coatings: []int{4}, suffix: "-40", name: "40-Coated"},
	{code: 11, coatings: []int{4}, suffix: "-50", name: "50-Coated", sizes: [][2]int{{8282, 6240}, {8184, 6140}, {8176, 6132}}},
	{code: 11, coatings: []int{5}, suffix: "-50", name: "50-Coated5"},
	{code: 15, coatings: []int{5}, suffix: "-50c", name: "50-15-Coated5", sizes: [][2]int{{8374, 6304}, {8384, 6304}, {8280, 6208}, {8272, 6200}}},
	{code: 12, coatings: []int{4}, suffix: "-60", name: "60-Coated", sizes: [][2]int{{9044, 6732}, {8964, 6716}, {8956, 6708}}},
	{suffix: "-80", name: "80-Coated", sizes: [][2]int{{10320, 7752}}, minPixels: 10320 * 7752, maxPixels: 10520 * 8000},
	{code: 17, coatings: []int{5}, suffix: "-100c", name: "100-17-Coated5", sizes: [][2]int{{12000, 8816}, {11608, 8708}, {11600, 8700}}},
	{code: 20, coatings: []int{6}, suffix: "-100c", name: "100-20-Coated6", sizes: [][2]int{{11904, 8842}, {11664, 8750}, {11656, 8742}}},
}

// hasSize tells if a picture has the size of the sensor.
//
// Parameters:
//   - width, height: the size of the picture.
func (h *hasselbladSensor) hasSize(width, height int) bool {
	pixels := width * height
	return slices.Contains(h.sizes, [2]int{width, height}) || pixels >= h.minPixels && pixels < h.maxPixels
}

// hasselbladNamer finds the name of a Hasselblad camera.
type hasselbladNamer struct {
	*libRaw
	body      string // the name of the camera without its number
	suffix    string // the text about the sensor
	addSuffix bool   // true if the name of the camera does not have the suffix
	named     bool   // true if the normalized name is known
}

// beforeLast gives the part of a text before the last separator, or the full text.
//
// Parameters:
//   - text: the text.
//   - separator: the byte to find.
func beforeLast(text string, separator byte) string {
	if i := strings.LastIndexByte(text, separator); i >= 0 {
		return text[:i]
	}
	return text
}

// parseHassyModel finds the body and the sensor of a Hasselblad picture, and sets the name of the
// camera.
func (lr *libRaw) parseHassyModel() {
	h, id, notes := &hasselbladNamer{libRaw: lr, addSuffix: true}, &lr.id, &lr.notes.hasselblad
	id.model = strings.TrimPrefix(id.model, " ")
	if notes.format == hfUnknown {
		notes.format = lr.hassyFormat()
	}
	h.findBody()
	if !h.useSensorCode() {
		h.useSize()
	}
	size := [2]int{lr.sizes.rawWidth, lr.sizes.rawHeight}
	if size[0] == 4090 {
		id.model = "V96C"
	}
	notes.uncropped = size[0] == 4090 || size == [2]int{8384, 6304} ||
		slices.ContainsFunc(hasselbladSensors, func(s hasselbladSensor) bool { return len(s.sizes) > 0 && s.sizes[0] == size })
	if id.model != "" && h.addSuffix {
		id.model += h.suffix
	}
	if !(id.dngVersion != 0 && notes.sensorCode == 13 && notes.coatingCode == 4) {
		switch notes.format {
		case hf3FR, hfImacon:
			id.normalizedModel += "-3FR"
		case hfFFF, hfHasselbladDNG, hfAdobeDNGFromPhocusDNG:
			id.normalizedModel += "-FFF"
		}
	}
	if id.normalizedModel != "" && !lr.color.hasMatrix {
		lr.color.hasMatrix = lr.adobeCoeff(id.makerIndex, id.normalizedModel, true)
	}
}

// findBody finds the name of the camera or of the digital back. The model in the file can also be
// the name of the trigger or of the body that has the back.
func (h *hasselbladNamer) findBody() {
	id, color := &h.id, &h.color
	unit := beforeLast(color.uniqueCameraModel, '/')
	if h.notes.hasselblad.format == hfAdobeDNG {
		unit = beforeLast(color.localizedCameraModel, '-')
		if containsFold(color.uniqueCameraModel, "coated") {
			id.normalizedModel, h.named = color.uniqueCameraModel, true
		}
		id.normalizedModel = strings.TrimPrefix(id.normalizedModel, "Hasselblad ")
	}
	if hasPrefixFold(unit, "Hasselblad ") {
		unit = unit[len("Hasselblad "):]
	}
	// useUnit replaces the name with the name of the digital back.
	useUnit := func() {
		if unit != "" {
			id.model = unit
		}
	}
	// A slash is between the back and the body.
	hasBody := slices.ContainsFunc([]string{id.model, color.localizedCameraModel, color.uniqueCameraModel},
		func(name string) bool { return strings.Contains(name, "/") && !strings.HasSuffix(name, "/") })
	h.body = beforeLast(id.model, '/')
	if slices.ContainsFunc(hasselbladTriggers, func(name string) bool { return containsFold(id.model, name) }) {
		useUnit()
	}
	if !hasBody && len(id.model) > 2 {
		if strings.Contains(id.model[2:], "-") {
			h.addSuffix = false // The model has the body, the version and the number of pixels.
		} else {
			useUnit()
		}
	}
	switch {
	case strings.Contains(id.model, "503CWD"):
		id.model = pick(strings.HasPrefix(tail(id.model, 6), "II"), "CFVII", "CFV")
	case strings.Contains(id.model, "Hasselblad") && charAt(id.model, 10) != ' ':
		id.model = "CFV"
	default:
		for _, name := range hasselbladBacks {
			if containsFold(id.model, name) {
				if h.addSuffix {
					id.model = name
				}
				break
			}
		}
	}
}

// setName sets the name for the table of the color matrices, if the file does not have it.
//
// Parameters:
//   - name: the name.
func (h *hasselbladNamer) setName(name string) {
	if !h.named && name != "" {
		h.id.normalizedModel, h.named = name, true
	}
}

// useSensorCode finds the name from the number of the sensor in the notes. It gives false if the
// file does not have the number.
func (h *hasselbladNamer) useSensorCode() bool {
	id, notes := &h.id, &h.notes.hasselblad
	i := slices.IndexFunc(hasselbladSensors, func(s hasselbladSensor) bool {
		return s.code != 0 && s.code == notes.sensorCode && slices.Contains(s.coatings, notes.coatingCode)
	})
	if i < 0 {
		return false
	}
	sensor := &hasselbladSensors[i]
	h.suffix = sensor.suffix
	h.setName(sensor.name)
	switch sensor.name {
	case "39-Coated":
		id.model, h.addSuffix = "H3DII", true
	case "50-Coated":
		if strings.HasPrefix(id.model, "H3D") {
			id.model, h.suffix = "H3DII-50", ""
		}
	case "50-15-Coated5":
		if strings.HasPrefix(h.body, "CFV II 50C") || strings.HasPrefix(h.body, "X1D") {
			h.useSecond50c()
		}
	}
	return true
}

// useSecond50c sets the name for the second type of the sensor with 50 million pixels.
func (h *hasselbladNamer) useSecond50c() {
	h.notes.hasselblad.sensorSubCode = 2
	h.addSuffix = false
	for _, name := range []string{"CFV II 50C", "X1D II 50C"} {
		if hasPrefixFold(h.body, name) {
			h.id.model = name
			h.id.normalizedModel += "-II"
			return
		}
	}
	h.id.model = "X1D-50c"
}

// useSize finds the sensor from the size of the raw data.
func (h *hasselbladNamer) useSize() {
	id, notes, s := &h.id, &h.notes.hasselblad, &h.sizes
	i := slices.IndexFunc(hasselbladSensors, func(sensor hasselbladSensor) bool { return sensor.hasSize(s.rawWidth, s.rawHeight) })
	if s.rawWidth == 4090 {
		i = 0
	}
	if i < 0 {
		return
	}
	sensor := &hasselbladSensors[i]
	h.suffix = sensor.suffix
	name, code, coating := sensor.name, sensor.code, 0
	starts := func(text string) bool { return strings.HasPrefix(id.model, text) }
	switch name {
	case "39-Uncoated":
		if starts("H3D") {
			h.addSuffix = false
			// has tells if one of the names has a text.
			has := func(text string) bool {
				return strings.Contains(h.color.uniqueCameraModel+"\n"+h.color.localizedCameraModel+"\n"+id.model, text)
			}
			if (notes.format == hfImacon || has("H3D-39")) && !has("II") {
				id.model = "H3D-39"
			} else {
				id.model, name, coating = "H3DII-39", "39-Coated", 4
			}
		}
	case "40-Coated5":
		coating = 5
		if starts("H4D") {
			name, coating = "40-Coated", 4
		}
	case "50-Coated":
		switch {
		case starts("H5D"):
			name, coating = "50-Coated5", 5
		case starts("H3D"):
			id.model, h.addSuffix, coating = "H3DII-50", false, 4
		default:
			code = 0
		}
	case "50-15-Coated5", "60-Coated", "100-17-Coated5", "100-20-Coated6":
		coating = sensor.coatings[0]
	}
	h.setName(name)
	if notes.sensorCode == 0 {
		notes.sensorCode = code
	}
	if notes.coatingCode == 0 {
		notes.coatingCode = coating
	}
	if name == "50-15-Coated5" && (s.rawWidth == 8384 || strings.HasPrefix(h.body, "X1D") || strings.HasPrefix(h.body, "CFV II")) {
		h.useSecond50c()
	}
}

// hassyFormat finds the kind of a Hasselblad file from its metadata.
func (lr *libRaw) hassyFormat() int {
	notes := &lr.notes.hasselblad
	switch {
	case lr.id.dngVersion != 0 && !strings.HasPrefix(lr.id.software, "Adobe"):
		return hfHasselbladDNG
	case lr.id.dngVersion != 0:
		if lr.color.originalRawFileName == "" || lr.color.localizedCameraModel == "" || !containsFold(lr.color.uniqueCameraModel, "coated") {
			return hfAdobeDNGFromPhocusDNG
		}
		return hfAdobeDNG
	case notes.nIFDCM[0] != -1 && notes.nIFDCM[1] == -1 && notes.mnColorMatrix[0][0] == 0:
		return hf3FR
	}
	return hfFFF
}

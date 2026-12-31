// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from normalize_model.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strings"
)

// cameraNumber is the number of a camera in the notes, and its name.
type cameraNumber struct {
	id   uint64
	name string
}

// canonNumbers has the names of the EOS cameras.
var canonNumbers = []cameraNumber{
	{1042, "EOS M50"},
	{2065, "EOS M6 Mark II"},
	{2066, "EOS M200"},
	{18087936, "EOS D30"},
	{23494656, "EOS D60"},
	{57933824, "EOS M3"},
	{58982400, "EOS M10"},
	{60030976, "EOS M5"},
	{60293120, "EOS M100"},
	{67567616, "EOS M6"},
	{1073741824 + 536, "EOS R5 C"},
	{canonBase + 1, "EOS-1D"},
	{canonBase + 359, "EOS-1Ds"},
	{canonBase + 360, "EOS 10D"},
	{canonBase + 361, "EOS-1D Mark III"},
	{canonBase + 368, "EOS 300D"},
	{canonBase + 372, "EOS-1D Mark II"},
	{canonBase + 373, "EOS 20D"},
	{canonBase + 374, "EOS 450D"},
	{canonBase + 392, "EOS-1Ds Mark II"},
	{canonBase + 393, "EOS 350D"},
	{canonBase + 400, "EOS 40D"},
	{canonBase + 531, "EOS 5D"},
	{canonBase + 533, "EOS-1Ds Mark III"},
	{canonBase + 536, "EOS 5D Mark II"},
	{canonBase + 562, "EOS-1D Mark II N"},
	{canonBase + 564, "EOS 30D"},
	{canonBase + 566, "EOS 400D"},
	{canonBase + 592, "EOS 7D"},
	{canonBase + 594, "EOS 500D"},
	{canonBase + 596, "EOS 1000D"},
	{canonBase + 609, "EOS 50D"},
	{canonBase + 617, "EOS-1D X"},
	{canonBase + 624, "EOS 550D"},
	{canonBase + 641, "EOS-1D Mark IV"},
	{canonBase + 645, "EOS 5D Mark III"},
	{canonBase + 646, "EOS 600D"},
	{canonBase + 647, "EOS 60D"},
	{canonBase + 648, "EOS 1100D"},
	{canonBase + 649, "EOS 7D Mark II"},
	{canonBase + 769, "EOS 650D"},
	{canonBase + 770, "EOS 6D"},
	{canonBase + 804, "EOS-1D C"},
	{canonBase + 805, "EOS 70D"},
	{canonBase + 806, "EOS 700D"},
	{canonBase + 807, "EOS 1200D"},
	{canonBase + 808, "EOS-1D X Mark II"},
	{canonBase + 817, "EOS M"},
	{canonBase + 838, "EOS 100D"},
	{canonBase + 839, "EOS 760D"},
	{canonBase + 841, "EOS 5D Mark IV"},
	{canonBase + 848, "EOS 80D"},
	{canonBase + 853, "EOS M2"},
	{canonBase + 898, "EOS 5DS"},
	{canonBase + 915, "EOS 750D"},
	{canonBase + 1025, "EOS 5DS R"},
	{canonBase + 1028, "EOS 1300D"},
	{canonBase + 1029, "EOS 800D"},
	{canonBase + 1030, "EOS 6D Mark II"},
	{canonBase + 1032, "EOS 77D"},
	{canonBase + 1047, "EOS 200D"},
	{canonBase + 1057, "EOS R5"},
	{canonBase + 1058, "EOS 3000D"},
	{canonBase + 1060, "EOS R"},
	{canonBase + 1064, "EOS-1D X Mark III"},
	{canonBase + 1074, "EOS 1500D"},
	{canonBase + 1075, "EOS RP"},
	{canonBase + 1077, "EOS 850D"},
	{canonBase + 1078, "EOS 250D"},
	{canonBase + 1079, "EOS 90D"},
	{canonBase + 1104, "EOS R3"},
	{canonBase + 1107, "EOS R6"},
	{canonBase + 1124, "EOS R7"},
	{canonBase + 1125, "EOS R10"},
	{canonBase + 1128, "EOS M50 Mark II"},
	{canonBase + 1152, "EOS R50"},
	{canonBase + 1153, "EOS R6 Mark II"},
	{canonBase + 1159, "EOS R8"},
	{canonBase + 1173, "EOS R1"},
	{canonBase + 1174, "EOS R5 Mark II"},
	{canonBase + 1176, "EOS R100"},
}

// sonyNumbers has the names of the Sony cameras.
var sonyNumbers = []cameraNumber{
	{2, "DSC-R1"},
	{256, "DSLR-A100"},
	{257, "DSLR-A900"},
	{258, "DSLR-A700"},
	{259, "DSLR-A200"},
	{260, "DSLR-A350"},
	{261, "DSLR-A300"},
	{262, "DSLR-A900"},
	{263, "DSLR-A380"},
	{264, "DSLR-A330"},
	{265, "DSLR-A230"},
	{266, "DSLR-A290"},
	{269, "DSLR-A850"},
	{270, "DSLR-A850"},
	{273, "DSLR-A550"},
	{274, "DSLR-A500"},
	{275, "DSLR-A450"},
	{278, "NEX-5"},
	{279, "NEX-3"},
	{280, "SLT-A33"},
	{281, "SLT-A55"},
	{282, "DSLR-A560"},
	{283, "DSLR-A580"},
	{284, "NEX-C3"},
	{285, "SLT-A35"},
	{286, "SLT-A65"},
	{287, "SLT-A77"},
	{288, "NEX-5N"},
	{289, "NEX-7"},
	{290, "NEX-VG20"},
	{291, "SLT-A37"},
	{292, "SLT-A57"},
	{293, "NEX-F3"},
	{294, "SLT-A99"},
	{295, "NEX-6"},
	{296, "NEX-5R"},
	{297, "DSC-RX100"},
	{298, "DSC-RX1"},
	{299, "NEX-VG900"},
	{300, "NEX-VG30"},
	{302, "ILCE-3000"},
	{303, "SLT-A58"},
	{305, "NEX-3N"},
	{306, "ILCE-7"},
	{307, "NEX-5T"},
	{308, "DSC-RX100M2"},
	{309, "DSC-RX10"},
	{310, "DSC-RX1R"},
	{311, "ILCE-7R"},
	{312, "ILCE-6000"},
	{313, "ILCE-5000"},
	{317, "DSC-RX100M3"},
	{318, "ILCE-7S"},
	{319, "ILCA-77M2"},
	{339, "ILCE-5100"},
	{340, "ILCE-7M2"},
	{341, "DSC-RX100M4"},
	{342, "DSC-RX10M2"},
	{344, "DSC-RX1RM2"},
	{346, "ILCE-QX1"},
	{347, "ILCE-7RM2"},
	{350, "ILCE-7SM2"},
	{353, "ILCA-68"},
	{354, "ILCA-99M2"},
	{355, "DSC-RX10M3"},
	{356, "DSC-RX100M5"},
	{357, "ILCE-6300"},
	{358, "ILCE-9"},
	{360, "ILCE-6500"},
	{362, "ILCE-7RM3"},
	{363, "ILCE-7M3"},
	{364, "DSC-RX0"},
	{365, "DSC-RX10M4"},
	{366, "DSC-RX100M6"},
	{367, "DSC-HX99"},
	{369, "DSC-RX100M5A"},
	{371, "ILCE-6400"},
	{372, "DSC-RX0M2"},
	{373, "DSC-HX95"},
	{374, "DSC-RX100M7"},
	{375, "ILCE-7RM4"},
	{376, "ILCE-9M2"},
	{378, "ILCE-6600"},
	{379, "ILCE-6100"},
	{380, "ZV-1"},
	{381, "ILCE-7C"},
	{382, "ZV-E10"},
	{383, "ILCE-7SM3"},
	{384, "ILCE-1"},
	{385, "ILME-FX3"},
	{386, "ILCE-7RM3A"},
	{387, "ILCE-7RM4A"},
	{388, "ILCE-7M4"},
	{390, "ILCE-7RM5"},
	{391, "ILME-FX30"},
	{392, "ILCE-9M3"},
	{393, "ZV-E1"},
	{394, "ILCE-6700"},
	{395, "ZV-1M2"},
	{396, "ILCE-7CR"},
	{397, "ILCE-7CM2"},
	{398, "ILX-LR1"},
	{399, "ZV-E10M2"},
	{406, "ILME-FX2"},
}

// fujiAliases has the other names of the cameras. See aliasOf.
var fujiAliases = []string{
	"@DBP for GX680", "DX-2000", "@F500EXR", "F505EXR", "@F600EXR", "F605EXR", "@F770EXR", "F775EXR", "@HS10", "HS10 HS11", "@HS20EXR", "HS22EXR", "@HS30EXR", "HS33EXR", "HS35EXR", "@S5100",
	"S5500", "@S5200", "S5600", "@S6000fd", "S6500fd", "@S9000", "S9500", "@S9100", "S9600", "@S200EXR", "S205EXR", "@X-T1 IR", "X-T1IR", "@GFX 100 II", "GFX100 II", "@GFX 100S II",
	"GFX100S II", "@GFX 100S", "GFX100S", "@GFX 50S II", "GFX50S II",
}

// kodakAliases has the other names of the cameras. See aliasOf.
var kodakAliases = []string{
	"@DCS Pro 14N", "Camerz ZDS 14", "@DCS720X", "SCS2000", "@DCS520C", "EOS D2000C", "EOS D2000", "@DCS560C", "EOS D6000C", "EOS D6000", "@DCS460M", "DCS460A", "@DCS460", "DCS460C", "DCS460D", "@DCS465",
	"DCS465C", "DCS465D", "@EOSDCS1", "EOSDCS1B", "EOSDCS1C", "@EOSDCS3", "EOSDCS3B", "EOSDCS3C",
}

// kodakMonochrome has the cameras that have a sensor without color filters.
var kodakMonochrome = []string{
	"DCS420M", "DCS420A", "DCS420I", "DCS460M", "DCS460A", "DCS460I", "DCS465M", "DCS465A", "DCS465I", "DCS560M", "DCS660M", "DCS760M", "EOS D2000M", "EOS D6000M", "EOSDCS1M", "EOSDCS1I",
	"EOSDCS3M", "EOSDCS3I", "EOSDCS5M", "EOSDCS5I", "NC2000M", "NC2000A", "NC2000I",
}

// leafAliases has the other names of the cameras. See aliasOf.
var leafAliases = []string{"@Aptus-II 5", "DM22", "@Aptus-II 6", "DM28", "@Aptus-II 7", "DM33", "@Aptus-II 8", "DM40", "@Aptus-II 10", "DM56"}

// minoltaAliases has the other names of the cameras. See aliasOf.
var minoltaAliases = []string{"@DG-5D", "DYNAX 5D", "MAXXUM 5D", "ALPHA-5 DIGITAL", "ALPHA SWEET DIGITAL", "@DG-7D", "DYNAX 7D", "MAXXUM 7D", "ALPHA-7 DIGITAL"}

// nikonAliases has the other names of the cameras. See aliasOf.
var nikonAliases = []string{
	"@COOLPIX 2100", "E2100", "@COOLPIX 2500", "E2500", "@COOLPIX 3200", "E3200", "@COOLPIX 3700", "E3700", "@COOLPIX 4300", "E4300", "@COOLPIX 4500", "E4500", "@COOLPIX 5000", "E5000", "@COOLPIX 5400", "E5400",
	"@COOLPIX 5700", "E5700", "@COOLPIX 8400", "E8400", "@COOLPIX 8700", "E8700", "@COOLPIX 8800", "E8800", "@COOLPIX 700", "E700", "@COOLPIX 800", "E800", "@COOLPIX 880", "E880", "@COOLPIX 900", "E900",
	"@COOLPIX 950", "E950", "@COOLPIX 990", "E990", "@COOLPIX 995", "E995", "@COOLPIX P7700", "COOLPIX Deneb", "@COOLPIX P7800", "COOLPIX Kalon",
}

// olympusAliases has the other names of the cameras. See aliasOf.
var olympusAliases = []string{
	"@AIR A01", "AIR-A01", "@C-3030Z", "C3030Z", "@C-5050Z", "C5050Z", "@C-5060WZ", "C5060WZ", "@C-7000Z", "C7000Z", "C70Z,C7000Z", "C70Z", "@C-7070WZ", "C7070WZ", "@C-8080WZ", "C8080WZ",
	"@C-350Z", "C350Z", "X200,D560Z,C350Z", "X200", "D560Z", "@C-740UZ", "C740UZ", "@C-770UZ", "C770UZ", "@E-20", "E-20,E-20N,E-20P", "E-20N", "E-20P", "@E-M10 Mark II", "E-M10MarkII", "E-M10_M2",
	"piX 5oo", "@E-M10 Mark III", "E-M10MarkIII", "E-M10_M3", "@E-M10 Mark IV", "E-M10MarkIV", "E-M10_M4", "@E-M1 Mark II", "E-M1MarkII", "E-M1_M2", "@E-M1 Mark III", "E-M1MarkIII", "E-M1_M3", "@E-M5 Mark II", "E-M5MarkII", "E-M5_M2",
	"@E-M5 Mark III", "E-M5MarkIII", "E-M5_M3", "@OM-1 Mark II", "OM-1MarkII", "OM-1_M2", "@SH-2", "SH-3", "@SP-310", "SP310", "@SP-320", "SP320", "@SP-350", "SP350", "@SP-500UZ", "SP500UZ",
	"@SP-510UZ", "SP510UZ", "@SP-550UZ", "SP550UZ", "@SP-560UZ", "SP560UZ", "@SP-565UZ", "SP565UZ", "@SP-570UZ", "SP570UZ", "@Stylus 1", "STYLUS1", "STYLUS1s", "STYLUS1,1s",
}

// panasonicAliases has the other names of the cameras. See aliasOf.
var panasonicAliases = []string{
	"@DMC-FX150", "DMC-FX180", "@DC-FZ1000M2", "DC-FZ10002", "V-Lux 5", "@DMC-FZ1000", "V-LUX (Typ 114)", "@DMC-FZ2500", "DMC-FZ2000", "DMC-FZH1", "@DMC-FZ100", "V-LUX 2", "@DMC-FZ150", "V-LUX 3", "@DMC-FZ200", "V-LUX 4",
	"@DMC-FZ300", "DMC-FZ330", "@DMC-FZ35", "DMC-FZ38", "@DMC-FZ40", "DMC-FZ42", "DMC-FZ45", "DC-FZ40", "DC-FZ42", "DC-FZ45", "@DMC-FZ50", "V-LUX 1", "V-LUX1", "@DMC-FZ70", "DMC-FZ72", "@DC-FZ80",
	"DC-FZ81", "DC-FZ82", "DC-FZ83", "DC-FZ85", "@DMC-LC1", "DIGILUX 2", "Digilux 2", "DIGILUX2", "@DMC-LF1", "C (Typ 112)", "@DC-LX100M2", "D-Lux 7", "@DMC-LX100", "D-LUX (Typ 109)", "D-Lux (Typ 109)", "@DMC-LX1",
	"D-Lux2", "D-LUX2", "D-LUX 2", "@DMC-LX2", "D-LUX 3", "D-LUX3", "@DMC-LX3", "D-LUX 4", "@DMC-LX5", "D-LUX 5", "@DMC-LX7", "D-LUX 6", "@DMC-LX9", "DMC-LX10", "DMC-LX15", "@DMC-ZS100",
	"DMC-ZS110", "DMC-TZ100", "DMC-TZ101", "DMC-TZ110", "DMC-TX1", "@DC-ZS200", "DC-ZS220", "DC-TZ200", "DC-TZ202", "DC-TZ220", "DC-TZ200D", "DC-TZ202D", "DC-TZ220D", "DC-ZS200D", "DC-ZS220DDC-TX2", "C-Lux",
	"CAM-DC25", "@DMC-ZS40", "DMC-TZ60", "DMC-TZ61", "@DMC-ZS50", "DMC-TZ70", "DMC-TZ71", "@DMC-ZS60", "DMC-TZ80", "DMC-TZ81", "DMC-TZ82", "DMC-TZ85", "@DC-ZS70", "DC-TZ90", "DC-TZ91", "DC-TZ92",
	"DC-TZ93", "@DC-ZS80", "DC-TZ95", "DC-TZ96", "DC-TZ97", "@DC-G100", "DC-G110", "@DC-G99", "DC-G90", "DC-G91", "DC-G95", "@DMC-G7", "DMC-G70", "@DMC-G8", "DMC-G80", "DMC-G81",
	"DMC-G85", "@DMC-GH4", "AG-GH4", "CGO4", "@DC-GF10", "DC-GF90", "DC-GX880", "@DC-GF9", "DC-GX850", "DC-GX800", "@DMC-GM1", "DMC-GM1S", "@DMC-GX85", "DMC-GX80", "DMC-GX7MK2", "@DC-GX9",
	"DC-GX7MK3", "@DMC-L1", "DIGILUX 3", "DIGILUX3",
}

// pentaxAliases has the other names of the cameras. See aliasOf.
var pentaxAliases = []string{
	"@*istDL2", "*ist DL2", "GX-1L", "@*istDS2", "*ist DS2", "GX-1S", "@*istDL", "*ist DL", "@*istDS", "*ist DS", "@*istD", "*ist D", "@K10D", "GX10", "GX-10", "@K20D",
	"GX20", "GX-20", "@K-m", "K2000",
}

// samsungAliases has the other names of the cameras. See aliasOf.
var samsungAliases = []string{"@EX1", "TL500", "@NX U", "EK-GN100", "EK-GN110", "EK-GN120", "EK-KN120", "Galaxy NX", "@NX mini", "NXF1", "@WB2000", "TL350"}

// canonNoRename has the EOS cameras whose names in the file stay the same.
var canonNoRename = []uint64{canonBase + 1312, canonBase + 1376}

// nameOf gives the name of a camera, or an empty text.
//
// Parameters:
//   - list: the cameras.
//   - id: the number of the camera.
func nameOf(list []cameraNumber, id uint64) string {
	for _, c := range list {
		if c.id == id {
			return c.name
		}
	}
	return ""
}

// normalizeModel finds the maker and the name of the camera in the tables. Many cameras have
// different names in different countries, and some makers sell the cameras of other makers.
func (lr *libRaw) normalizeModel() {
	id := &lr.id
	lr.findRealMaker()
	switch id.makerIndex {
	case cameramakerApple:
		if name := lr.color.uniqueCameraModel; name != "" && (strings.HasPrefix(id.model, "iPad") || strings.HasPrefix(id.model, "iPhone")) {
			id.model = name
		}
	case cameramakerKodak:
		letter := charAt(id.model, 6)
		if strings.HasPrefix(id.model, "NC2000") && letter != 'A' && letter != 'I' && letter != 'M' ||
			strings.HasPrefix(id.model, "DCS4") && letter == ' ' {
			id.model = clipText(id.model, 6)
		}
	case cameramakerRicoh:
		if strings.HasPrefix(id.model, "GXR") {
			lr.setGXRModel()
		}
	}
	id.normalizedModel = id.model
	switch id.makerIndex {
	case cameramakerCanon:
		lr.normalizeCanon()
	case cameramakerFujifilm:
		lr.useAlias(fujiAliases)
	case cameramakerHasselblad:
		lr.parseHassyModel()
	case cameramakerMamiya:
		if lr.useAlias(phaseOneAliases) {
			id.makerIndex = cameramakerPhaseOne
		}
		if lr.useAlias(leafAliases) {
			id.makerIndex = cameramakerLeaf
		}
	case cameramakerLeaf:
		lr.useAlias(leafAliases)
		id.normalizedModel, _, _ = strings.Cut(id.normalizedModel, "(")
	case cameramakerKonica, cameramakerMinolta:
		lr.normalizeMinolta()
	case cameramakerNikon:
		lr.useAlias(nikonAliases)
	case cameramakerOlympus:
		lr.useAlias(olympusAliases)
		if lr.ident.uniqueId == 0 {
			lr.ident.uniqueId = map[string]uint64{"C-740UZ": olympusC740UZ, "C-770UZ": olympusC770UZ}[id.normalizedModel]
		}
	case cameramakerPanasonic, cameramakerLeica, cameramakerYuneec:
		if lr.useAlias(panasonicAliases) {
			id.makerIndex = cameramakerPanasonic
		}
	case cameramakerPentax:
		if lr.ident.uniqueId == 0 {
			lr.ident.uniqueId = map[string]uint64{"Optio S V1.01": pentaxOptioS101, "Optio 33WR": pentaxOptio33WR}[id.model]
		}
		lr.useAlias(pentaxAliases)
		if strings.HasPrefix(id.model, "GR") {
			id.makerIndex, id.maker = cameramakerRicoh, "Ricoh"
		}
	case cameramakerPhaseOne:
		lr.useAlias(phaseOneAliases)
		if strings.Contains(lr.notes.phaseOneFirmware, "Achromatic") {
			id.colors, id.filters = 1, 0
		}
	case cameramakerSamsung:
		lr.normalizeSamsung()
	case cameramakerSony:
		if name := nameOf(sonyNumbers, lr.ident.uniqueId); name != "" {
			if id.normalizedModel = name; id.maker == "Sony" {
				id.model = name
			}
		}
	case cameramakerKodak:
		lr.normalizeKodak()
	}
}

// useAlias sets the usual name of the camera, if the name in the file is an other name. It gives
// true if the camera is in the list.
//
// Parameters:
//   - names: the list. See aliasOf.
func (lr *libRaw) useAlias(names []string) bool {
	name := aliasOf(names, lr.id.model)
	if name != "" {
		lr.id.normalizedModel = name
	}
	return name != "" || slices.Contains(names, "@"+lr.id.model)
}

// findRealMaker finds the maker of the cameras that have the name of a different company.
func (lr *libRaw) findRealMaker() {
	index, model := &lr.id.makerIndex, lr.id.model
	starts := func(text string) bool { return strings.HasPrefix(model, text) }
	switch *index {
	case cameramakerVluu:
		*index = cameramakerSamsung
	case cameramakerSamsung:
		if slices.Contains([]uint64{samsungGX1S, samsungGX1L, samsungGX10, samsungGX20}, lr.ident.uniqueId) {
			*index = cameramakerPentax
		}
	case cameramakerUnknown:
		if containsFold(model, "Google") {
			*index = cameramakerGoogle
		}
	case cameramakerHasselblad:
		if lr.unpacker.isSony {
			*index = cameramakerSony
		}
	case cameramakerOmDigital:
		*index = cameramakerOlympus
	case cameramakerClauss:
		if lr.ident.uniqueId == olyCode("S0059") {
			*index = cameramakerOlympus
		}
	case cameramakerCanon:
		if starts("EOS D2000") || starts("EOS D6000") || starts("EOSDCS") {
			*index = cameramakerKodak
		}
	case cameramakerPhotoControl:
		if hasPrefixFold(model, "Camerz ZDS 14") {
			*index = cameramakerKodak
		}
	}
}

// setGXRModel sets the name of a Ricoh GXR from the lens unit, which includes the sensor.
func (lr *libRaw) setGXRModel() {
	unit := lr.notes.ricoh.lensUnit
	if unit == 0 {
		for _, u := range []struct {
			text string
			unit int
		}{{"50mm", 1}, {"S10", 2}, {"P10", 3}, {"28mm", 5}, {"A16", 6}} {
			if strings.Contains(lr.color.uniqueCameraModel, u.text) {
				unit = u.unit
				break
			}
		}
	}
	if name := map[int]string{1: "A12 50mm", 2: "S10", 3: "P10", 5: "A12 28mm", 6: "A16", 8: "Mount A12"}[unit]; name != "" {
		lr.id.model = "GXR " + name
	}
}

// normalizeCanon finds the name of an EOS camera from its number, or the number from the name.
func (lr *libRaw) normalizeCanon() {
	id, number := &lr.id, &lr.ident.uniqueId
	if *number != 0 {
		if name := nameOf(canonNumbers, *number); name != "" && !slices.Contains(canonNoRename, *number) && id.model != "EOS Ra" {
			id.model, id.normalizedModel = name, name
		}
		return
	}
	name := tail(lr.color.uniqueCameraModel, 6)
	if id.dngVersion == 0 || name == "" || strings.HasPrefix(name, "PowerShot") {
		return
	}
	if id.model == "EOS Ra" {
		name = "EOS R"
	}
	for _, c := range canonNumbers {
		if c.name == name {
			*number = c.id
			if id.model != "EOS Ra" {
				id.normalizedModel = name
			}
			return
		}
	}
}

// normalizeMinolta finds the usual name of the cameras of Konica Minolta.
func (lr *libRaw) normalizeMinolta() {
	id := &lr.id
	if lr.madeBy(cameramakerKonica) && hasPrefixFold(id.model, "DiMAGE") {
		id.makerIndex, id.maker = cameramakerMinolta, "Minolta"
		return
	}
	name := aliasOf(minoltaAliases, strings.ToUpper(id.model))
	if name != "" {
		id.normalizedModel = name
	}
	if name != "" || slices.Contains(minoltaAliases, "@"+id.model) {
		id.makerIndex, id.maker = cameramakerMinolta, "Minolta"
	}
}

// normalizeSamsung finds the usual name of the Samsung cameras.
func (lr *libRaw) normalizeSamsung() {
	// The file has all the names of these cameras in one text.
	for _, names := range [][2]string{{"WB5500", "HZ50W"}, {"WB5000", "HZ25W"}, {"WB550", "HZ15W"}, {"WB500", "HZ10W"}} {
		if strings.Contains(lr.id.model, names[0]) || strings.Contains(lr.id.model, names[1]) {
			lr.id.model, lr.id.normalizedModel = names[0], names[0]
			return
		}
	}
	lr.useAlias(samsungAliases)
}

// normalizeKodak finds the usual name of the Kodak cameras.
func (lr *libRaw) normalizeKodak() {
	id := &lr.id
	id.normalizedModel = singleSpaces(removeFold(removeFold(id.normalizedModel, "EasyShare"), "ZOOM"))
	lr.useAlias(kodakAliases)
	if id.model == "40" {
		id.model, id.normalizedModel = "DC40", "DC40"
	}
	for _, name := range []string{"DC25", "DC50", "DC120"} {
		if strings.Contains(id.model, name) {
			id.model, id.normalizedModel = name, name
			break
		}
	}
	if slices.ContainsFunc(kodakMonochrome, func(name string) bool { return strings.HasPrefix(id.model, name) }) {
		id.colors, id.filters = 1, 0
	}
}

// aliasOf finds a model in a list of names, and gives the name of its group. It gives an empty
// text if the list does not have the model, or if the model is the name of a group.
//
// Parameters:
//   - names: the list, in which the name of a group starts with "@" and is before its aliases.
//   - model: the model to find.
func aliasOf(names []string, model string) string {
	group := ""
	for _, name := range names {
		if name[0] == '@' {
			group = name[1:]
			if model == group {
				return ""
			}
		} else if model == name {
			return group
		}
	}
	return ""
}

// olyCode gives the number for the code of five characters that identifies an Olympus camera.
//
// Parameters:
//   - code: the characters.
func olyCode(code string) uint64 {
	var id uint64
	for i := 0; i < len(code); i++ {
		id = id<<8 | uint64(code[i])
	}
	return id
}

// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from cameralist.cpp and normalize_model.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// makers has the numbers and the short names of the camera makers. The first name that is a part
// of the text in the file is the maker.
var makers = []struct {
	index int
	name  string
}{
	{cameramakerAgfa, "AgfaPhoto"},
	{cameramakerApple, "Apple"},
	{cameramakerBroadcom, "Broadcom"},
	{cameramakerCanon, "Canon"},
	{cameramakerCasio, "Casio"},
	{cameramakerCine, "CINE"},
	{cameramakerEpson, "Epson"},
	{cameramakerFujifilm, "Fujifilm"},
	{cameramakerMamiya, "Mamiya"},
	{cameramakerMotorola, "Motorola"},
	{cameramakerKodak, "Kodak"},
	{cameramakerKonica, "Konica"},
	{cameramakerMinolta, "Minolta"},
	{cameramakerLeica, "Leica"},
	{cameramakerNikon, "Nikon"},
	{cameramakerNokia, "Nokia"},
	{cameramakerOlympus, "Olympus"},
	{cameramakerOmDigital, "OM Digital"},
	{cameramakerRicoh, "Ricoh"},
	{cameramakerPentax, "Pentax"},
	{cameramakerPhaseOne, "Phase One"},
	{cameramakerPhaseOne, "PhaseOne"},
	{cameramakerSamsung, "Samsung"},
	{cameramakerSigma, "Sigma"},
	{cameramakerSinar, "Sinar"},
	{cameramakerSony, "Sony"},
	{cameramakerYI, "YI"},
	{cameramakerAlcatel, "Alcatel"},
	{cameramakerAptina, "Aptina"},
	{cameramakerAVT, "AVT"},
	{cameramakerBaumer, "Baumer"},
	{cameramakerClauss, "Clauss"},
	{cameramakerContax, "Contax"},
	{cameramakerCreative, "Creative"},
	{cameramakerDJI, "DJI"},
	{cameramakerFoculus, "Foculus"},
	{cameramakerGeneric, "Generic"},
	{cameramakerGione, "Gione"},
	{cameramakerGitup, "GITUP"},
	{cameramakerHasselblad, "Hasselblad"},
	{cameramakerHTC, "HTC"},
	{cameramakerIMobile, "I_Mobile"},
	{cameramakerImacon, "Imacon"},
	{cameramakerISG, "ISG"},
	{cameramakerJKImaging, "JK Imaging"},
	{cameramakerLeaf, "Leaf"},
	{cameramakerLenovo, "Lenovo"},
	{cameramakerLG, "LG"},
	{cameramakerLogitech, "Logitech"},
	{cameramakerMatrix, "Matrix"},
	{cameramakerMeizu, "Meizu"},
	{cameramakerMicron, "Micron"},
	{cameramakerNGM, "NGM"},
	{cameramakerOmniVison, "OmniVison"},
	{cameramakerPanasonic, "Panasonic"},
	{cameramakerPhotron, "Photron"},
	{cameramakerPixelink, "Pixelink"},
	{cameramakerPolaroid, "Polaroid"},
	{cameramakerRollei, "Rollei"},
	{cameramakerRoverShot, "RoverShot"},
	{cameramakerSMaL, "SMaL"},
	{cameramakerSTMicro, "ST Micro"},
	{cameramakerTHL, "THL"},
	{cameramakerXiaomi, "Xiaomi"},
	{cameramakerXiaoyi, "Xiayi"},
	{cameramakerYuneec, "Yuneec"},
	{cameramakerDXO, "DxO"},
	{cameramakerRED, "Red"},
	{cameramakerPhotoControl, "Photo Control"},
	{cameramakerGoogle, "Google"},
	{cameramakerGoPro, "GoPro"},
	{cameramakerParrot, "Parrot"},
	{cameramakerZeiss, "Zeiss"},
	{cameramakerOnePlus, "OnePlus"},
	{cameramakerVivo, "Vivo"},
	{cameramakerHMDGlobal, "HMD Global"},
	{cameramakerHuawei, "Huawei"},
	{cameramakerRaspberryPi, "RaspberryPi"},
}

// simplifyMakeModel gives the short name of the maker, the model without the name of the maker,
// and the number of the maker, which is 0 for a maker that is not in the table.
//
// Parameters:
//   - maker, model: the names from the file.
func simplifyMakeModel(maker, model string) (string, string, int) {
	index := cameramakerUnknown
	for _, m := range makers {
		if containsFold(maker, m.name) {
			index = m.index
			break
		}
	}
	switch {
	case index == cameramakerHMDGlobal && hasPrefixFold(model, "Nokia"):
		index = cameramakerNokia
	case index == cameramakerJKImaging && hasPrefixFold(model, "Kodak"):
		index = cameramakerKodak
	case index == cameramakerRicoh && hasPrefixFold(model, "PENTAX"):
		index = cameramakerPentax
	}
	for _, m := range makers {
		if index == m.index {
			maker = m.name
			break
		}
	}
	if index == cameramakerKodak || index == cameramakerLeica {
		if i := indexFold(model, " DIGITAL CAMERA"); i >= 0 {
			model = model[:i]
		} else {
			model, _, _ = strings.Cut(model, "FILE VERSION")
		}
	}
	maker, model = strings.TrimRight(maker, spaces), strings.TrimRight(model, spaces)
	if len(model) > len(maker) && hasPrefixFold(model, maker) && model[len(maker)] == ' ' {
		model = model[len(maker)+1:]
	}
	if rest, ok := strings.CutPrefix(model, "FinePix"); ok && index == cameramakerFujifilm {
		model = strings.TrimPrefix(rest, " ")
	} else if index == cameramakerKodak || index == cameramakerKonica {
		model = strings.TrimPrefix(model, "Digital Camera ")
	}
	return maker, model, index
}

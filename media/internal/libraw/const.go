// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from libraw_const.h in LibRaw 0.22.3.

package libraw

const (
	cameramakerAVT          = 5
	cameramakerAgfa         = 1
	cameramakerAlcatel      = 2
	cameramakerApple        = 3
	cameramakerAptina       = 4
	cameramakerBaumer       = 6
	cameramakerBroadcom     = 7
	cameramakerCine         = 10
	cameramakerCanon        = 8
	cameramakerCasio        = 9
	cameramakerClauss       = 11
	cameramakerContax       = 12
	cameramakerCreative     = 13
	cameramakerDJI          = 14
	cameramakerDXO          = 15
	cameramakerEpson        = 16
	cameramakerFoculus      = 17
	cameramakerFujifilm     = 18
	cameramakerGitup        = 21
	cameramakerGeneric      = 19
	cameramakerGione        = 20
	cameramakerGoPro        = 23
	cameramakerGoogle       = 22
	cameramakerHMDGlobal    = 75
	cameramakerHTC          = 25
	cameramakerHuawei       = 76
	cameramakerHasselblad   = 24
	cameramakerISG          = 73
	cameramakerIMobile      = 26
	cameramakerImacon       = 27
	cameramakerJKImaging    = 28
	cameramakerKodak        = 29
	cameramakerKonica       = 30
	cameramakerLG           = 34
	cameramakerLeaf         = 31
	cameramakerLeica        = 32
	cameramakerLenovo       = 33
	cameramakerLogitech     = 35
	cameramakerMamiya       = 36
	cameramakerMatrix       = 37
	cameramakerMeizu        = 38
	cameramakerMicron       = 39
	cameramakerMinolta      = 40
	cameramakerMotorola     = 41
	cameramakerNGM          = 42
	cameramakerNikon        = 43
	cameramakerNokia        = 44
	cameramakerOlympus      = 45
	cameramakerOmDigital    = 78
	cameramakerOmniVison    = 46
	cameramakerOnePlus      = 72
	cameramakerPanasonic    = 47
	cameramakerParrot       = 48
	cameramakerPentax       = 49
	cameramakerPhaseOne     = 50
	cameramakerPhotoControl = 51
	cameramakerPhotron      = 52
	cameramakerPixelink     = 53
	cameramakerPolaroid     = 54
	cameramakerRED          = 55
	cameramakerRaspberryPi  = 77
	cameramakerRicoh        = 56
	cameramakerRollei       = 57
	cameramakerRoverShot    = 58
	cameramakerSMaL         = 62
	cameramakerSTMicro      = 64
	cameramakerSamsung      = 59
	cameramakerSigma        = 60
	cameramakerSinar        = 61
	cameramakerSony         = 63
	cameramakerTHL          = 65
	cameramakerUnknown      = 0
	cameramakerVivo         = 74
	cameramakerVluu         = 66
	cameramakerXiaoyi       = 68
	cameramakerXiaomi       = 67
	cameramakerYI           = 69
	cameramakerYuneec       = 70
	cameramakerZeiss        = 71
)

const (
	exiftagTypeAscii     = 2
	exiftagTypeByte      = 1
	exiftagTypeDouble    = 12
	exiftagTypeFloat     = 11
	exiftagTypeIFD       = 13
	exiftagTypeIfd8      = 18
	exiftagTypeLong      = 4
	exiftagTypeRational  = 5
	exiftagTypeSbyte     = 6
	exiftagTypeShort     = 3
	exiftagTypeSlong     = 9
	exiftagTypeSrational = 10
	exiftagTypeSshort    = 8
	exiftagTypeUndefined = 7
)

const (
	ftZoomLens = 2
)

const (
	hf3FR                   = 1
	hfAdobeDNG              = 5
	hfAdobeDNGFromPhocusDNG = 6
	hfFFF                   = 2
	hfHasselbladDNG         = 4
	hfImacon                = 3
	hfUnknown               = 0
)

const (
	internalThumbnailDNGYcbcr   = 10
	internalThumbnailJpeg       = 4
	internalThumbnailJpegxl     = 11
	internalThumbnailKodakRGB   = 3
	internalThumbnailKodakThumb = 1
	internalThumbnailKodakYcbcr = 2
	internalThumbnailLayer      = 5
	internalThumbnailPPM        = 7
	internalThumbnailPpm16      = 8
	internalThumbnailRollei     = 6
	internalThumbnailUnknown    = 0
)

const (
	wbiAuto            = 82
	wbiAuto1           = 85
	wbiBW              = 120
	wbiCloudy          = 10
	wbiCustom          = 83
	wbiCustom1         = 90
	wbiCustom2         = 91
	wbiCustom3         = 92
	wbiCustom4         = 93
	wbiD50             = 23
	wbiD55             = 20
	wbiD65             = 21
	wbiD75             = 22
	wbiDaylight        = 1
	wbiFLD             = 12
	wbiFLL             = 16
	wbiFLN             = 13
	wbiFLW             = 14
	wbiFLWW            = 15
	wbiFineWeather     = 9
	wbiFlash           = 4
	wbiFluorescent     = 2
	wbiFluorescentHigh = 66
	wbiIllA            = 17
	wbiKelvin          = 254
	wbiPCSet1          = 96
	wbiPCSet2          = 97
	wbiPCSet3          = 98
	wbiPCSet4          = 99
	wbiPCSet5          = 100
	wbiShade           = 11
	wbiSunset          = 64
	wbiTungsten        = 3
	wbiUnderwater      = 65
	wbiUnknown         = 0
)

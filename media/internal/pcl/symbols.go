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

package pcl

import (
	"github.com/avsuite-go/picturemagic/media/internal/typeface"
	"golang.org/x/text/encoding/charmap"
)

// setNumber returns the number of a symbol set from its usual name, which has a number and a letter.
func setNumber(number int, letter byte) int { return number*32 + int(letter) - 64 }

// These are the symbol sets with a special function.
var (
	setRoman8    = setNumber(8, 'U')
	setUnicode   = setNumber(18, 'N')
	setSymbol    = setNumber(19, 'M')
	setWingdings = setNumber(579, 'L')
)

// roman8 has the characters of the usual symbol set from the code 160.
const roman8 = "\u00a0ÀÂÈÊËÎÏ´`^¨~ÙÛ₤¯Ýý°ÇçÑñ¡¿¤£¥§ƒ¢âêôûáéóúàèòùäëöüÅîØÆåíøæÄìÖÜÉïßÔÁÃãÐðÍÌÓÒÕõŠšÚŸÿÞþ·µ¶¾—¼½ªº«■»±"

// wingdings has the usual characters of the font Wingdings. The characters are pairs of the letter for the code and the picture.
const wingdings = "l●n■o□p❐q❑r❒s⬧t⧫u◆v❖w⬥J☺K😐L☹(☎)✆*✉!✏\"✂Q✈R☼T❄m❍N☠F☞E☜G☝H☟I✋V✞Y✡Z☪[☯j&"

// wingdingsHigh continues the list for the codes from 128.
var wingdingsHigh = map[int]rune{0x9e: '·', 0x9f: '•', 0xa1: '○', 0xa7: '▪', 0xa8: '◻', 0xaa: '✦', 0xab: '★', 0xd8: '➢', 0xdc: '➲',
	0xdf: '←', 0xe0: '→', 0xe1: '↑', 0xe2: '↓', 0xe8: '➔', 0xf0: '⇨', 0xfb: '✗', 0xfc: '✓', 0xfd: '☒', 0xfe: '☑'}

// charmaps has the symbol sets that are also code pages of computers.
var charmaps = map[int]*charmap.Charmap{
	setNumber(0, 'N'): charmap.ISO8859_1, setNumber(2, 'N'): charmap.ISO8859_2, setNumber(4, 'N'): charmap.ISO8859_4,
	setNumber(5, 'N'): charmap.ISO8859_9, setNumber(6, 'N'): charmap.ISO8859_10, setNumber(9, 'N'): charmap.ISO8859_15,
	setNumber(10, 'N'): charmap.ISO8859_5, setNumber(12, 'N'): charmap.ISO8859_7,
	setNumber(10, 'U'): charmap.CodePage437, setNumber(11, 'U'): charmap.CodePage437, setNumber(12, 'U'): charmap.CodePage850,
	setNumber(13, 'U'): charmap.CodePage858, setNumber(17, 'U'): charmap.CodePage852, setNumber(3, 'R'): charmap.CodePage866,
	setNumber(9, 'U'): charmap.Windows1252, setNumber(19, 'U'): charmap.Windows1252, setNumber(9, 'E'): charmap.Windows1250,
	setNumber(9, 'R'): charmap.Windows1251, setNumber(9, 'G'): charmap.Windows1253, setNumber(5, 'T'): charmap.Windows1254,
	setNumber(19, 'L'): charmap.Windows1257, setNumber(7, 'H'): charmap.ISO8859_8, setNumber(9, 'J'): charmap.Windows1252,
}

// national has the sets that replace some characters of ASCII. The characters are pairs.
var national = map[int]string{
	setNumber(1, 'E'): "#£~¯", setNumber(1, 'F'): "#£@à[°\\ç]§`µ{é|ù}è~¨", setNumber(1, 'G'): "@§[Ä\\Ö]Ü{ä|ö}ü~ß",
	setNumber(0, 'I'): "#£@§[°\\ç]é`ù{à|ò}è~ì", setNumber(0, 'S'): "$¤@É[Ä\\Ö]Å^Ü`é{ä|ö}å~ü", setNumber(2, 'S'): "#£@§[¡\\Ñ]¿{°|ñ}ç",
	setNumber(1, 'D'): "[Æ\\Ø]Å{æ|ø}å", setNumber(0, 'D'): "[Æ\\Ø]Å{æ|ø}å",
}

// paired returns the character that follows a different one in a list, or 0.
func paired(list string, r rune) rune {
	runes := []rune(list)
	for i := 0; i+1 < len(runes); i += 2 {
		if runes[i] == r {
			return runes[i+1]
		}
	}
	return 0
}

// runeOf returns the character of a code, or 0.
//
// Parameters:
//   - set: the number of the symbol set. An unknown set has the characters of [setRoman8].
//   - code: the code.
func runeOf(set, code int) rune {
	switch {
	case set == setUnicode || code > 0xff:
		return rune(code)
	case set == setSymbol:
		return typeface.SymbolRune(byte(code))
	case set == setWingdings:
		if code >= 0x80 {
			return wingdingsHigh[code]
		}
		return paired(wingdings, rune(code))
	case charmaps[set] != nil:
		return charmaps[set].DecodeByte(byte(code))
	case code >= 0x7f && code < 0xa0 || code < ' ' || code == 0xff:
		return 0
	case code >= 0xa0:
		return []rune(roman8)[code-0xa0]
	}
	if r := paired(national[set], rune(code)); r != 0 {
		return r
	}
	return rune(code)
}

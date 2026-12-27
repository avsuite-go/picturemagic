# Test fonts

These fonts have only the characters that the tests use.

| File | Origin | Licence |
| --- | --- | --- |
| `truetype.ttf` | DejaVu Serif 2.37 | Bitstream Vera and Arev licences, [text](https://github.com/dejavu-fonts/dejavu-fonts/blob/version_2_37/LICENSE) |
| `opentype.otf` | Source Sans 3 Italic 3.052 | SIL Open Font License 1.1, [text](https://github.com/adobe-fonts/source-sans/blob/3.052R/LICENSE.md) |
| `type1.pfb`, `type1.afm` | Bitstream Charter, from `font-bitstream-type1` 1.0.4 of X.Org | The notice below |

The fonts from DejaVu and Source Sans have different names here, because their licences do not permit the original names for a changed font. The program `pyftsubset` of fontTools removed the other characters:

```
pyftsubset FONT --text="Hamburgefonstiv AVATAR To,. 0123456789 éÄçfi#&@%?" --hinting --legacy-kern \
    --drop-tables+=GPOS,GSUB,GDEF,DSIG,FFTM --obfuscate-names
```

The file `type.xml` gives names to the fonts. The families are not the correct ones, so that the tests can examine how the program selects a font.

## Copyright of Bitstream Charter

(c) Copyright 1989-1992, Bitstream Inc., Cambridge, MA.

You are hereby granted permission under all Bitstream propriety rights to use, copy, modify, sublicense, sell, and redistribute the 4 Bitstream Charter (r) Type 1 outline fonts and the 4 Courier Type 1 outline fonts for any purpose and without restriction; provided, that this notice is left intact on all copies of such fonts and that Bitstream's trademark is acknowledged as shown below on all unmodified copies of the 4 Charter Type 1 fonts.

BITSTREAM CHARTER is a registered trademark of Bitstream Inc.

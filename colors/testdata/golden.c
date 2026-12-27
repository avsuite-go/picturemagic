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
// This program writes golden.txt with the results of the C library. It uses the colors that are already in the file:
//
//	cc $(pkg-config --cflags --libs --static MagickCore-7.Q16HDRI) -o golden golden.c -lm
//	./golden < golden.txt > new.txt && mv new.txt golden.txt
//
// The variable PKG_CONFIG_PATH must contain the directory lib/pkgconfig of the reference build. The fields of a line are the text,
// the result, the color space, the depth, alpha, the five components, the name, the function and the hexadecimal digits.
#include <stdio.h>
#include <string.h>
#include "MagickCore/MagickCore.h"

int main(int argc, char **argv) {
    char line[4096], name[4096], function[4096], hex[4096];
    MagickCoreGenesis(*argv, MagickFalse);
    ExceptionInfo *exception = AcquireExceptionInfo();
    while (fgets(line, sizeof(line), stdin) != NULL) {
        PixelInfo p;
        line[strcspn(line, "\t\n")] = '\0';
        if (QueryColorCompliance(line, AllCompliance, &p, exception) == MagickFalse) {
            printf("%s\t0\n", line);
            continue;
        }
        // Go stores the components with 32 bits.
        p.red = (float) p.red, p.green = (float) p.green, p.blue = (float) p.blue, p.black = (float) p.black;
        p.alpha = (float) p.alpha;
        QueryColorname(NULL, &p, SVGCompliance, name, exception);
        GetColorTuple(&p, MagickFalse, function);
        GetColorTuple(&p, MagickTrue, hex);
        printf("%s\t1\t%s\t%zu\t%d\t%.9g %.9g %.9g %.9g %.9g\t%s\t%s\t%s\n", line,
               CommandOptionToMnemonic(MagickColorspaceOptions, p.colorspace), p.depth, p.alpha_trait != UndefinedPixelTrait,
               p.red, p.green, p.blue, p.black, p.alpha, name, function, hex);
    }
    return 0;
}

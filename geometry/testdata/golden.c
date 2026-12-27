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
// This program writes golden.txt with the results of the C library. It uses the geometries that are already in the file:
//
//	cc $(pkg-config --cflags --libs --static MagickCore-7.Q16HDRI) -o golden golden.c -lm
//	./golden < golden.txt > new.txt && mv new.txt golden.txt
//
// The variable PKG_CONFIG_PATH must contain the directory lib/pkgconfig of the reference build.
//
// The input of a line is the size of the image, the size of the page, the gravity and the text. Tabs separate the fields. The
// output fields are the results of ParseGeometry, ParseAbsoluteGeometry, ParseRegionGeometry, ParsePageGeometry and
// ParseGravityGeometry.
#include <stdio.h>
#include <string.h>
#include "MagickCore/MagickCore.h"

// print writes the flags and the area, after a tab.
static void print(MagickStatusType flags, RectangleInfo r) {
    printf("\t%x %zu %zu %zd %zd", (unsigned) flags, r.width, r.height, r.x, r.y);
}

int main(int argc, char **argv) {
    char line[4096];
    MagickCoreGenesis(*argv, MagickFalse);
    ExceptionInfo *exception = AcquireExceptionInfo();
    Image *image = AcquireImage(NULL, exception);
    while (fgets(line, sizeof(line), stdin) != NULL) {
        int gravity;
        char *text = strchr(line, '\t');
        if (text == NULL || sscanf(line, "%zu %zu %zu %zu %d", &image->columns, &image->rows, &image->page.width,
                                   &image->page.height, &gravity) != 5) {
            fprintf(stderr, "wrong line: %s", line);
            return 1;
        }
        image->gravity = (GravityType) gravity;
        text++;
        text[strcspn(text, "\t\n")] = '\0';
        printf("%s", line);

        GeometryInfo info;
        MagickStatusType flags = ParseGeometry(text, &info);
        printf("\t%x %.17g %.17g %.17g %.17g %.17g", (unsigned) flags, info.rho, info.sigma, info.xi, info.psi, info.chi);
        RectangleInfo r = {7, 9, 11, 13};
        flags = ParseAbsoluteGeometry(text, &r);
        print(flags, r);
        flags = ParseRegionGeometry(image, text, &r, exception);
        print(flags, r);
        flags = ParsePageGeometry(image, text, &r, exception);
        print(flags, r);
        flags = ParseGravityGeometry(image, text, &r, exception);
        print(flags, r);
        printf("\n");
    }
    return 0;
}

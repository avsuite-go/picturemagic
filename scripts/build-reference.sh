#!/usr/bin/env bash
# Build the C version of ImageMagick that the port is compared with.
#
# Usage: scripts/build-reference.sh OUTPUT_DIR
#
# OUTPUT_DIR receives bin/magick. The script does nothing if the program is already there.
# CI uses the hash of this file as the cache key, so each change here causes a new build.
set -euo pipefail

# Git compares the source with this hash, so no other checksum is necessary. It is the tag 7.1.2-39.
readonly COMMIT=78c281cbc555634425fc09879061b6529f5201c7
readonly URL=https://github.com/ImageMagick/ImageMagick.git

output=${1:?usage: build-reference.sh OUTPUT_DIR}
mkdir -p "$output"
output=$(cd "$output" && pwd)

if [[ -x "$output/bin/magick" ]]; then
    echo "The reference build is already in $output"
    exit 0
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

git init --quiet "$work"
cd "$work"
git fetch --quiet --depth 1 "$URL" "$COMMIT"
git checkout --quiet FETCH_HEAD

# Build a pinned version of libjpeg-turbo, because the library jpeg of imagelibs is a port of this version. The plain C code
# gives the same results on each processor.
readonly JPEG_VERSION=3.2.2
readonly JPEG_SHA256=6d47c2b56790451c118a7a5d6a905c7a0f0ca51ba7adeaf5321f576d95ed385a
curl --fail --silent --show-error --location --retry 3 --output "$work/jpeg.tar.gz" \
    "https://github.com/libjpeg-turbo/libjpeg-turbo/releases/download/$JPEG_VERSION/libjpeg-turbo-$JPEG_VERSION.tar.gz"
echo "$JPEG_SHA256  $work/jpeg.tar.gz" | sha256sum --check --quiet
mkdir "$work/jpeg"
tar -xzf "$work/jpeg.tar.gz" -C "$work/jpeg" --strip-components=1
cmake -S "$work/jpeg" -B "$work/jpeg/build" -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$work/libraries" \
    -DCMAKE_INSTALL_LIBDIR=lib -DENABLE_SHARED=0 -DWITH_SIMD=0 -DWITH_TURBOJPEG=0 -DWITH_JPEG8=1 > /dev/null
cmake --build "$work/jpeg/build" --target install --parallel "$(nproc)" > /dev/null

# The standard build: 16-bit samples that are stored as floating-point numbers.
# OpenMP is off, so that the order of the operations is always the same.
# The libraries are explicit, so that the program does not depend on the machine.
# libtiff has its own copy of libjpeg. The linker must not connect it to the pinned version.
export PKG_CONFIG_PATH="$work/libraries/lib/pkgconfig" CPPFLAGS="-I$work/libraries/include"
export LDFLAGS="-L$work/libraries/lib -Wl,--exclude-libs,libjpeg.a"
./configure --prefix="$output" --quiet \
    --with-quantum-depth=16 --enable-hdri \
    --disable-shared --enable-static --disable-docs --disable-openmp --disable-opencl --disable-dpc \
    --without-magick-plus-plus --without-perl --without-modules --without-x \
    --without-djvu --without-dmr --without-dps --without-flif --without-fontconfig --without-fpx --without-freetype \
    --without-gslib --without-gvc --without-heic --without-jbig --without-jxl --without-lcms \
    --without-lqr --without-lzma --without-openexr --without-openjp2 --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-webp --without-wmf --without-xml --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff --with-jpeg --with-fftw
# With FFTW, the program finds a part of an image with an approximate method. The port uses the exact method, which is the usual one
# without FFTW. Thus only the operations "-fft" and "-ift" can use the library.
sed -i 's/defined(MAGICKCORE_FFTW_DELEGATE)/0/' MagickCore/compare.c
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

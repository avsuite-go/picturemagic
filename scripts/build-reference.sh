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

# The libraries of these formats have a pinned version, because the libraries of imagelibs are ports of these versions. The plain C
# code gives the same results on each processor.

# library builds a library and installs it for the build of ImageMagick.
#
# Usage: library NAME SHA256 URL CMAKE_OPTIONS...
library() {
    local name=$1 checksum=$2 url=$3
    shift 3
    curl --fail --silent --show-error --location --retry 3 --output "$work/$name.tar.gz" "$url"
    echo "$checksum  $work/$name.tar.gz" | sha256sum --check --quiet
    mkdir "$work/$name"
    tar -xzf "$work/$name.tar.gz" -C "$work/$name" --strip-components=1
    cmake -S "$work/$name" -B "$work/$name/out" -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$work/libraries" \
        -DCMAKE_INSTALL_LIBDIR=lib "$@" > /dev/null
    cmake --build "$work/$name/out" --target install --parallel "$(nproc)" > /dev/null
}

library jpeg 6d47c2b56790451c118a7a5d6a905c7a0f0ca51ba7adeaf5321f576d95ed385a \
    https://github.com/libjpeg-turbo/libjpeg-turbo/releases/download/3.2.2/libjpeg-turbo-3.2.2.tar.gz \
    -DENABLE_SHARED=0 -DWITH_SIMD=0 -DWITH_TURBOJPEG=0 -DWITH_JPEG8=1
# The type Release of OpenJPEG has the option -ffast-math, which changes the results.
library openjpeg a695fbe19c0165f295a8531b1e4e855cd94d0875d2f88ec4b61080677e27188a \
    https://github.com/uclouvain/openjpeg/archive/refs/tags/v2.5.4.tar.gz \
    -DCMAKE_BUILD_TYPE=None -DCMAKE_C_FLAGS="-O2 -DNDEBUG" -DBUILD_SHARED_LIBS=OFF -DBUILD_CODEC=OFF
library webp 93a852c2b3efafee3723efd4636de855b46f9fe1efddd607e1f42f60fc8f2136 \
    https://github.com/webmproject/libwebp/archive/refs/tags/v1.6.0.tar.gz \
    -DWEBP_ENABLE_SIMD=OFF -DWEBP_BUILD_{ANIM_UTILS,CWEBP,DWEBP,GIF2WEBP,IMG2WEBP,VWEBP,WEBPINFO,WEBPMUX,EXTRAS}=OFF

# The standard build: 16-bit samples that are stored as floating-point numbers.
# OpenMP is off, so that the order of the operations is always the same.
# The libraries are explicit, so that the program does not depend on the machine.
# libtiff has its own copies of libjpeg and libwebp. The linker must not connect it to the pinned versions.
export PKG_CONFIG_PATH="$work/libraries/lib/pkgconfig" CPPFLAGS="-I$work/libraries/include"
export LDFLAGS="-L$work/libraries/lib -Wl,--exclude-libs,ALL"
export LIBS=-lsharpyuv # A part of libwebp that configure does not find.
./configure --prefix="$output" --quiet \
    --with-quantum-depth=16 --enable-hdri \
    --disable-shared --enable-static --disable-docs --disable-openmp --disable-opencl --disable-dpc \
    --without-magick-plus-plus --without-perl --without-modules --without-x \
    --without-djvu --without-dmr --without-dps --without-flif --without-fontconfig --without-fpx --without-freetype \
    --without-gslib --without-gvc --without-heic --without-jbig --without-jxl --without-lcms \
    --without-lqr --without-lzma --without-openexr --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-wmf --without-xml --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff --with-jpeg --with-openjp2 --with-webp
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

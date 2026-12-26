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

# The standard build: 16-bit samples that are stored as floating-point numbers.
# OpenMP is off, so that the order of the operations is always the same.
# The libraries are explicit, so that the program does not depend on the machine.
./configure --prefix="$output" --quiet \
    --with-quantum-depth=16 --enable-hdri \
    --disable-shared --enable-static --disable-docs --disable-openmp --disable-opencl --disable-dpc \
    --without-magick-plus-plus --without-perl --without-modules --without-x \
    --without-djvu --without-dmr --without-dps --without-flif --without-fontconfig --without-fpx --without-freetype \
    --without-gslib --without-gvc --without-heic --without-jbig --without-jpeg --without-jxl --without-lcms \
    --without-lqr --without-lzma --without-openexr --without-openjp2 --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-webp --without-wmf --without-xml --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

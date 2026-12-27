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

# Get one commit of a Git repository. Git compares the source with the hash, so no other checksum is necessary.
#
# Parameters:
#   $1: the directory for the source
#   $2: the address of the repository
#   $3: the hash of the commit
get_commit() {
    git init --quiet "$1"
    git -C "$1" fetch --quiet --depth 1 "$2" "$3"
    git -C "$1" checkout --quiet FETCH_HEAD
}

# Build pinned versions of the libraries for HEIC, AVIF and AVCI. The module "media" is a port of this version of libheif.
get_commit "$work/libde265" https://github.com/strukturag/libde265.git ba62bf4cfb3242f3bf0a45617ff09e35236e4d82 # v1.1.3
get_commit "$work/dav1d" https://github.com/videolan/dav1d.git 1bc7375aeeee927dfff77d799098f558603bbb03 # 1.6.0
get_commit "$work/openh264" https://github.com/cisco/openh264.git 652bdb7719f30b52b08e506645a7322ff1b2cc6f # v2.6.0
get_commit "$work/libheif" https://github.com/strukturag/libheif.git 12a259a5882dd99d45ec5fc77e296a3b620d1e2e # v1.23.7
libraries=(-DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$work/libraries" -DCMAKE_PREFIX_PATH="$work/libraries"
    -DCMAKE_INSTALL_LIBDIR=lib -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DBUILD_SHARED_LIBS=OFF)
cmake -S "$work/libde265" -B "$work/libde265/build" "${libraries[@]}" -DENABLE_SIMD=OFF -DENABLE_SDL=OFF \
    -DENABLE_DECODER=OFF -DENABLE_ENCODER=OFF > /dev/null
cmake --build "$work/libde265/build" --target install --parallel "$(nproc)" > /dev/null
meson setup "$work/dav1d/build" "$work/dav1d" --buildtype release --default-library static --prefix "$work/libraries" \
    --libdir lib -Denable_asm=false -Denable_tools=false -Denable_tests=false > /dev/null
ninja -C "$work/dav1d/build" install > /dev/null
make --silent -C "$work/openh264" -j"$(nproc)" PREFIX="$work/libraries" USE_ASM=No install-static > /dev/null
PKG_CONFIG_PATH="$work/libraries/lib/pkgconfig" cmake -S "$work/libheif" -B "$work/libheif/build" "${libraries[@]}" \
    -DENABLE_PLUGIN_LOADING=OFF -DWITH_LIBDE265=ON -DWITH_DAV1D=ON -DWITH_DAV1D_PLUGIN=OFF -DWITH_OpenH264_DECODER=ON \
    -DWITH_X265=OFF -DWITH_X264=OFF -DWITH_AOM_DECODER=OFF -DWITH_AOM_ENCODER=OFF -DWITH_LIBSHARPYUV=OFF \
    -DWITH_EXAMPLES=OFF -DWITH_GDK_PIXBUF=OFF -DBUILD_TESTING=OFF -DBUILD_DOCUMENTATION=OFF > /dev/null
cmake --build "$work/libheif/build" --target install --parallel "$(nproc)" > /dev/null
# ImageMagick asks pkg-config for the libraries. Give it the list for static libraries, which has all of them.
sed -i -e 's/^Libs:.*/Libs: -L${libdir} -lheif -lde265 -ldav1d -lopenh264 -lstdc++ -lpthread -ldl -lm/' \
    -e 's/^Cflags:.*/Cflags: -I${includedir} -DLIBHEIF_STATIC_BUILD/' "$work/libraries/lib/pkgconfig/libheif.pc"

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
    --without-gslib --without-gvc --without-jbig --without-jxl --without-lcms \
    --without-lqr --without-lzma --without-openexr --without-openjp2 --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-webp --without-wmf --without-xml --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff --with-jpeg --with-heic
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

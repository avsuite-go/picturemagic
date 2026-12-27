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

# fetch downloads an archive, compares it with its checksum, and extracts it.
#
# Arguments: the address, the SHA-256 checksum, the directory for the files.
fetch() {
    curl --fail --silent --show-error --location --retry 5 --output "$work/archive.tar" "$1"
    echo "$2  $work/archive.tar" | sha256sum --check --quiet
    mkdir -p "$3"
    tar -xf "$work/archive.tar" -C "$3" --strip-components=1
}

# install_library builds a static library with CMake and installs it for the build of ImageMagick.
#
# Arguments: the directory of the source, the settings for CMake.
install_library() {
    local source=$1
    shift
    cmake -S "$source" -B "$source/build" -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$work/libraries" \
        -DCMAKE_INSTALL_LIBDIR=lib "$@" > "$work/library.log" 2>&1 &&
        cmake --build "$source/build" --target install --parallel "$(nproc)" >> "$work/library.log" 2>&1 ||
        { tail -n 100 "$work/library.log"; exit 1; }
}

# The libraries with a loss have pinned versions, because the packages in imagelibs are ports of these versions.
# The plain C code of libjpeg-turbo gives the same results on each processor.
fetch https://github.com/libjpeg-turbo/libjpeg-turbo/releases/download/3.2.2/libjpeg-turbo-3.2.2.tar.gz \
    6d47c2b56790451c118a7a5d6a905c7a0f0ca51ba7adeaf5321f576d95ed385a "$work/jpeg"
install_library "$work/jpeg" -DENABLE_SHARED=0 -DWITH_SIMD=0 -DWITH_TURBOJPEG=0 -DWITH_JPEG8=1

# The type Release of OpenJPEG has the option -ffast-math, which changes the results.
fetch https://github.com/uclouvain/openjpeg/archive/refs/tags/v2.5.4.tar.gz \
    a695fbe19c0165f295a8531b1e4e855cd94d0875d2f88ec4b61080677e27188a "$work/openjpeg"
install_library "$work/openjpeg" -DCMAKE_BUILD_TYPE=None -DCMAKE_C_FLAGS="-O2 -DNDEBUG" -DBUILD_SHARED_LIBS=OFF -DBUILD_CODEC=OFF

fetch https://github.com/webmproject/libwebp/archive/refs/tags/v1.6.0.tar.gz \
    93a852c2b3efafee3723efd4636de855b46f9fe1efddd607e1f42f60fc8f2136 "$work/webp"
install_library "$work/webp" -DWEBP_ENABLE_SIMD=OFF \
    -DWEBP_BUILD_{ANIM_UTILS,CWEBP,DWEBP,GIF2WEBP,IMG2WEBP,VWEBP,WEBPINFO,WEBPMUX,EXTRAS}=OFF

# The library freetype of imagelibs is a port of this version. Without the other libraries, the fonts always give the same results.
fetch https://download.savannah.gnu.org/releases/freetype/freetype-2.14.3.tar.xz \
    36bc4f1cc413335368ee656c42afca65c5a3987e8768cc28cf11ba775e785a5f "$work/freetype"
install_library "$work/freetype" -DBUILD_SHARED_LIBS=OFF -DFT_REQUIRE_ZLIB=ON \
    -DFT_DISABLE_{BZIP2,PNG,HARFBUZZ,BROTLI}=ON

# The commits of the libraries in third_party are those in the file deps.sh of libjxl.
fetch https://github.com/libjxl/libjxl/archive/refs/tags/v0.13.0.tar.gz \
    24d18c9af2d1f5a17730b3f8d3f70a5c16e5ac303f5d9d5fe9dc00cf7ca82af2 "$work/jxl"
fetch https://github.com/google/brotli/archive/db24a98aed38a16de78cc05ca15cdd8dc2a0d92d.tar.gz \
    113b9685dfc14dd2f3360d077283266eec2fbdfb0fe3e5600f11be151da0d68e "$work/jxl/third_party/brotli"
fetch https://github.com/google/highway/archive/457c891775a7397bdb0376bb1031e6e027af1c48.tar.gz \
    5124b0501c98d9930dbb065bfa1a5bbbd59ce0f12facb7e1e33aaef01a5f1f1a "$work/jxl/third_party/highway"
fetch https://github.com/google/skcms/archive/96d9171c94b937a1b5f0293de7309ac16311b722.tar.gz \
    9bb4b5bba0b7c04f6c2bce9ff713d61e23c9a20c4945161ae16290498ad74627 "$work/jxl/third_party/skcms"
install_library "$work/jxl" -DBUILD_SHARED_LIBS=OFF -DBUILD_TESTING=OFF -DCMAKE_C_COMPILER=clang -DCMAKE_CXX_COMPILER=clang++ \
    -DJPEGXL_ENABLE_TOOLS=OFF -DJPEGXL_ENABLE_BENCHMARK=OFF -DJPEGXL_ENABLE_EXAMPLES=OFF -DJPEGXL_ENABLE_DOXYGEN=OFF \
    -DJPEGXL_ENABLE_MANPAGES=OFF -DJPEGXL_ENABLE_JNI=OFF -DJPEGXL_ENABLE_SJPEG=OFF -DJPEGXL_ENABLE_OPENEXR=OFF
# The libraries depend on each other. In one archive, their order is not important.
{
    echo "create $work/libraries/lib/libjxl_all.a"
    printf "addlib $work/libraries/lib/lib%s.a\n" jxl jxl_threads jxl_cms brotlienc brotlidec brotlicommon hwy
    printf 'save\nend\n'
} | ar -M
# The configuration script reads the flags only from these files.
for name in libjxl libjxl_threads; do
    printf '%s\n' "Name: $name" "Description: JPEG XL" "Version: 0.13.0" "Cflags: -I$work/libraries/include" \
        "Libs: -L$work/libraries/lib -ljxl_all -lstdc++ -lpthread -lm" > "$work/libraries/lib/pkgconfig/$name.pc"
done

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
get_commit "$work/kvazaar" https://github.com/ultravideo/kvazaar.git e5f407fb94639e54ad9be62013d692dd0445fbbf # v2.3.2 and later corrections
get_commit "$work/rav1e" https://github.com/xiph/rav1e.git 9bcf74a1a4b10719f9ac13b90dabbf8fba42f929 # v0.8.0 and later corrections
get_commit "$work/openh264" https://github.com/cisco/openh264.git 652bdb7719f30b52b08e506645a7322ff1b2cc6f # v2.6.0
get_commit "$work/libheif" https://github.com/strukturag/libheif.git 12a259a5882dd99d45ec5fc77e296a3b620d1e2e # v1.23.7
install_library "$work/libde265" -DBUILD_SHARED_LIBS=OFF -DENABLE_SIMD=OFF -DENABLE_SDL=OFF -DENABLE_DECODER=OFF -DENABLE_ENCODER=OFF
meson setup "$work/dav1d/build" "$work/dav1d" --buildtype release --default-library static --prefix "$work/libraries" \
    --libdir lib -Denable_asm=false -Denable_tools=false -Denable_tests=false > /dev/null
ninja -C "$work/dav1d/build" install > /dev/null
make --silent -C "$work/openh264" -j"$(nproc)" PREFIX="$work/libraries" USE_ASM=No install-static > /dev/null
install_library "$work/kvazaar" -DBUILD_SHARED_LIBS=OFF -DBUILD_TESTS=OFF -DBUILD_KVAZAAR_BINARY=OFF
# rav1e is a Rust program. Build its C library without assembly code, and make the header with cbindgen.
cargo install --quiet --locked --version 0.29.4 --root "$work/cbindgen" cbindgen
(
    cd "$work/rav1e"
    cargo rustc --quiet --locked --release --lib --crate-type staticlib --no-default-features --features capi,threading
    mkdir -p "$work/libraries/include/rav1e"
    "$work/cbindgen/bin/cbindgen" --quiet --config cbindgen.toml --output "$work/libraries/include/rav1e/rav1e.h" .
    cp target/release/librav1e.a "$work/libraries/lib"
    printf '%s\n' "Name: rav1e" "Description: AV1 encoder" "Version: 0.8.0" "Cflags: -I$work/libraries/include/rav1e" \
        "Libs: -L$work/libraries/lib -lrav1e -lgcc_s -lutil -lrt -lpthread -lm -ldl -lc" > "$work/libraries/lib/pkgconfig/rav1e.pc"
)
PKG_CONFIG_PATH="$work/libraries/lib/pkgconfig" install_library "$work/libheif" -DCMAKE_PREFIX_PATH="$work/libraries" \
    -DBUILD_SHARED_LIBS=OFF -DENABLE_PLUGIN_LOADING=OFF -DWITH_LIBDE265=ON -DWITH_DAV1D=ON -DWITH_DAV1D_PLUGIN=OFF \
    -DWITH_OpenH264_DECODER=ON -DWITH_KVAZAAR=ON -DWITH_RAV1E=ON -DWITH_X265=OFF -DWITH_X264=OFF -DWITH_AOM_DECODER=OFF -DWITH_AOM_ENCODER=OFF \
    -DWITH_LIBSHARPYUV=OFF -DWITH_EXAMPLES=OFF -DWITH_GDK_PIXBUF=OFF -DBUILD_TESTING=OFF -DBUILD_DOCUMENTATION=OFF
# ImageMagick asks pkg-config for the libraries. Give it the list for static libraries, which has all of them.
sed -i -e 's/^Libs:.*/Libs: -L${libdir} -lheif -lde265 -ldav1d -lopenh264 -lkvazaar -lrav1e -lgcc_s -lstdc++ -lpthread -ldl -lm/' \
    -e 's/^Cflags:.*/Cflags: -I${includedir} -DLIBHEIF_STATIC_BUILD/' "$work/libraries/lib/pkgconfig/libheif.pc"

# Build the version of Little CMS that the library lcms of imagelibs is a port of. The results of pow, exp and log depend on the C
# library of the system, so Little CMS uses the same functions as the port, from Arm Optimized Routines. The new names of these
# functions prevent their use in ImageMagick.
readonly LCMS_COMMIT=7717fce0d85447ef3b2df0cca2e99207c15eeecd     # Version 2.20
readonly ROUTINES_COMMIT=864fb5e16e6fea44e74fd0f05bcd334e5d38c7ed # Version 24.01
get_commit "$work/lcms" https://github.com/mm2/Little-CMS "$LCMS_COMMIT"
get_commit "$work/routines" https://github.com/ARM-software/optimized-routines "$ROUTINES_COMMIT"
mkdir "$work/objects"
(
    cd "$work/objects"
    flags=(-O2 -ffp-contract=off -fno-builtin-pow -fno-builtin-exp -fno-builtin-log)
    math=()
    for name in pow exp log pow_log_data exp_data log_data math_err; do
        math+=("$work/routines/math/$name.c")
    done
    cc "${flags[@]}" -DHAVE_FAST_FMA=0 -DHAVE_FAST_ROUND=0 -DUSE_GLIBC_ABI=0 -I"$work/routines/math/include" -c "${math[@]}"
    # The directory "plugins" has a different licence. The build does not use it.
    printf '%s\n' "$work"/lcms/src/*.c | xargs -P "$(nproc)" -I{} cc "${flags[@]}" -I"$work/lcms/include" -c {}
    for object in *.o; do
        objcopy --redefine-sym pow=lcms_pow --redefine-sym exp=lcms_exp --redefine-sym log=lcms_log "$object"
    done
    ar rcs "$work/libraries/lib/liblcms2.a" ./*.o
)
cp "$work"/lcms/include/*.h "$work/libraries/include"
cat > "$work/libraries/lib/pkgconfig/lcms2.pc" << END
Name: lcms2
Description: Color profiles
Version: 2.20
Libs: -L$work/libraries/lib -llcms2 -lm
Cflags: -I$work/libraries/include
END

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
    --without-djvu --without-dmr --without-dps --without-flif --without-fontconfig --without-fpx \
    --without-gslib --without-gvc --without-jbig \
    --without-lqr --without-lzma --without-openexr --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-wmf --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff --with-jpeg --with-openjp2 --with-webp --with-jxl --with-heic \
    --with-xml --with-lcms --with-fftw --with-freetype
# With FFTW, the program finds a part of an image with an approximate method. The port uses the exact method, which is the usual one
# without FFTW. Thus only the operations "-fft" and "-ift" can use the library.
sed -i 's/defined(MAGICKCORE_FFTW_DELEGATE)/0/' MagickCore/compare.c
# The program must not use the fonts of this machine. The tests give the fonts.
printf '<typemap>\n</typemap>\n' > config/type.xml
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

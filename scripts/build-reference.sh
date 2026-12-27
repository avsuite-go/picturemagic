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

# Build the version of Little CMS that the library lcms of imagelibs is a port of. The results of pow, exp and log depend on the C
# library of the system, so Little CMS uses the same functions as the port, from Arm Optimized Routines. The new names of these
# functions prevent their use in ImageMagick.
readonly LCMS_COMMIT=7717fce0d85447ef3b2df0cca2e99207c15eeecd     # Version 2.20
readonly ROUTINES_COMMIT=864fb5e16e6fea44e74fd0f05bcd334e5d38c7ed # Version 24.01
for source in "lcms https://github.com/mm2/Little-CMS $LCMS_COMMIT" \
    "routines https://github.com/ARM-software/optimized-routines $ROUTINES_COMMIT"; do
    read -r name url commit <<< "$source"
    git init --quiet "$work/$name"
    git -C "$work/$name" fetch --quiet --depth 1 "$url" "$commit"
    git -C "$work/$name" checkout --quiet FETCH_HEAD
done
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
    --without-gslib --without-gvc --without-heic --without-jbig \
    --without-lqr --without-lzma --without-openexr --without-pango --without-raqm --without-raw \
    --without-rsvg --without-uhdr --without-wmf --without-zip --without-zstd \
    --with-zlib --with-bzlib --with-png --with-tiff --with-jpeg --with-openjp2 --with-webp --with-jxl --with-xml --with-lcms --with-fftw --with-freetype
# With FFTW, the program finds a part of an image with an approximate method. The port uses the exact method, which is the usual one
# without FFTW. Thus only the operations "-fft" and "-ift" can use the library.
sed -i 's/defined(MAGICKCORE_FFTW_DELEGATE)/0/' MagickCore/compare.c
# The program must not use the fonts of this machine. The tests give the fonts.
printf '<typemap>\n</typemap>\n' > config/type.xml
make --silent -j"$(nproc)"
make --silent install
"$output/bin/magick" -version

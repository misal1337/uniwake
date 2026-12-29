#!/usr/bin/env bash
# Builds libuniwake-rdp.so (FreeRDP + OpenSSL in one library) for one Android ABI, with Git Bash:
#   build-native.sh arm64-v8a      (phones and tablets; x86_64 is for testing in the emulator)
# Sources are downloaded from their projects' GitHub releases and checked against the SHA-256 below.
# Output: $WORK/out/<abi>/libuniwake-rdp.so, which build.ps1 puts in the APK.
set -euo pipefail
export MSYS2_ARG_CONV_EXCL="-DCMAKE_INSTALL_PREFIX="
abi=$1
here=$(cd "$(dirname "$0")" && pwd)
tools=${UNIWAKE_TOOLS:-$HOME/wcu-tools}
WORK=${UNIWAKE_FREERDP:-$HOME/uniwake-freerdp}
FREERDP=3.35.0
FREERDP_SHA=573106e98d0a5cc74d7321ac0966bc0a73a5e02f2c0acca72a2de30fbe39acb8
OPENSSL=openssl-4.0.1
OPENSSL_SHA=2db3f3a0d6ea4b59e1f094ace2c8cd536dffb87cdc39084c5afa1e6f7f37dd09
API=31
jobs=${JOBS:-8}

case $abi in
  arm64-v8a) ossl=android-arm64; triple=aarch64-linux-android ;;
  x86_64) ossl=android-x86_64; triple=x86_64-linux-android ;;
  *) echo "unknown ABI $abi"; exit 2 ;;
esac
ndk=$tools/android-ndk-r29
llvm=$ndk/toolchains/llvm/prebuilt/windows-x86_64/bin
cmake=$(ls -d "$tools"/cmake-*/bin | head -1)/cmake
export PATH=$llvm:$ndk/prebuilt/windows-x86_64/bin:$tools/ninja:$PATH
export ANDROID_NDK_ROOT=$ndk

fetch() { # url sha file
  [ -f "$WORK/$3" ] || { curl -fsSL -o "$WORK/$3.$abi" "$1"; mv "$WORK/$3.$abi" "$WORK/$3"; }
  echo "$2  $WORK/$3" | sha256sum -c - >/dev/null
}
mkdir -p "$WORK"
fetch "https://github.com/FreeRDP/FreeRDP/releases/download/$FREERDP/freerdp-$FREERDP.tar.gz" $FREERDP_SHA freerdp-$FREERDP.tar.gz
fetch "https://github.com/openssl/openssl/releases/download/$OPENSSL/$OPENSSL.tar.gz" $OPENSSL_SHA $OPENSSL.tar.gz

b=$WORK/$abi
inst=$b/inst
mkdir -p "$b"
# Keeps this PC's folder names out of the library. Through clang's environment, because FreeRDP records its CFLAGS.
export CCC_OVERRIDE_OPTIONS="# +-ffile-prefix-map=$(cygpath -m "$WORK")=. +-ffile-prefix-map=$(cygpath -m "$ndk")=ndk"
size="-ffunction-sections -fdata-sections -fvisibility=hidden"

if [ ! -f "$inst/lib/libssl.a" ]; then
  rm -rf "$b/$OPENSSL"; tar xzf "$WORK/$OPENSSL.tar.gz" -C "$b"
  cd "$b/$OPENSSL"
  cp -r "$here/perl/." .          # also where make's own perl calls (-I.) look
  export PERL5LIB=$here/perl
  CC=clang perl ./Configure $ossl no-shared no-module no-tests no-apps no-docs no-quic no-comp \
    -D__ANDROID_API__=$API -ffunction-sections -fdata-sections \
    --prefix=/uniwake --openssldir=/system/etc/security --libdir=lib
  make -j$jobs build_libs
  mkdir -p "$inst/lib" "$inst/include"
  cp libssl.a libcrypto.a "$inst/lib/"; cp -r include/openssl "$inst/include/"
fi

src=$b/freerdp
[ -d "$src" ] || { mkdir -p "$src.tmp"; tar xzf "$WORK/freerdp-$FREERDP.tar.gz" -C "$src.tmp" --strip-components=1; mv "$src.tmp" "$src"; }
m() { cygpath -m "$1"; }
if [ ! -f "$b/freerdp-build/.done" ]; then
  "$cmake" -S "$(m "$src")" -B "$(m "$b/freerdp-build")" -GNinja -DCMAKE_MAKE_PROGRAM="$(m "$tools/ninja/ninja.exe")" \
    -DCMAKE_TOOLCHAIN_FILE="$(m "$ndk/build/cmake/android.toolchain.cmake")" \
    -DANDROID_ABI=$abi -DANDROID_PLATFORM=android-$API -DANDROID_STL=none -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_C_FLAGS="$size -DJNI_OnLoad=winpr_JNI_OnLoad -DJNI_OnUnload=winpr_JNI_OnUnload" \
    -DCMAKE_INSTALL_PREFIX=/uniwake -DCMAKE_INSTALL_LIBDIR=lib -DBUILD_SHARED_LIBS=OFF -DCMAKE_FIND_ROOT_PATH="$(m "$inst")" \
    -DOPENSSL_ROOT_DIR="$(m "$inst")" -DOPENSSL_INCLUDE_DIR="$(m "$inst/include")" \
    -DOPENSSL_SSL_LIBRARY="$(m "$inst/lib/libssl.a")" -DOPENSSL_CRYPTO_LIBRARY="$(m "$inst/lib/libcrypto.a")" \
    -DWITHOUT_WINPR_3x_DEPRECATED=ON -DWITHOUT_FREERDP_3x_DEPRECATED=ON \
    -DWITH_INTERNAL_RC4=ON -DWITH_INTERNAL_MD4=ON -DWITH_INTERNAL_MD5=ON \
    -DWITH_CLIENT=OFF -DWITH_CLIENT_SDL=OFF -DWITH_CLIENT_COMMON=ON -DWITH_CLIENT_CHANNELS=ON -DWITH_CHANNELS=ON \
    -DWITH_SERVER=OFF -DWITH_SAMPLE=OFF -DWITH_MANPAGES=OFF -DBUILD_TESTING=OFF -DWITH_WINPR_TOOLS=OFF \
    -DWITH_FFMPEG=OFF -DWITH_SWSCALE=OFF -DWITH_OPENH264=OFF -DWITH_MEDIACODEC=OFF -DWITH_OPUS=OFF -DWITH_CAIRO=OFF \
    -DWITH_JSON_DISABLED=ON -DWITH_URIPARSER=OFF -DWITH_KRB5=OFF -DWITH_FUSE=OFF -DWITH_PCSC=OFF -DWITH_CUPS=OFF \
    -DCHANNEL_URBDRC=OFF -DCHANNEL_RDPECAM=OFF -DCHANNEL_PRINTER=OFF -DCHANNEL_SMARTCARD=OFF -DCHANNEL_TSMF=OFF -DCHANNEL_REMDESK=OFF \
    -DWITH_OPENSLES=ON -DWITH_VERBOSE_WINPR_ASSERT=OFF
  "$cmake" --build "$(m "$b/freerdp-build")" -j $jobs
  DESTDIR=$(m "$b/dest") "$cmake" --install "$(m "$b/freerdp-build")" >/dev/null
  cp -r "$b/dest/uniwake/." "$inst/"
  touch "$b/freerdp-build/.done"
fi

out=$WORK/out/$abi
mkdir -p "$out"
cpp=$src/client/Android/Studio/freeRDPCore/src/main/cpp
srcs=(); for f in "$cpp"/*.c "$here/uniwake_rdp.c"; do srcs+=("$(m "$f")"); done
"$llvm/clang" --target=$triple$API -std=gnu11 -O2 -fPIC -shared $size -Wno-everything \
  -I"$(m "$cpp")" -I"$(m "$inst/include/freerdp3")" -I"$(m "$inst/include/winpr3")" -I"$(m "$b/freerdp-build/include")" \
  "${srcs[@]}" -L"$(m "$inst/lib")" $(find "$inst/lib" -name '*.a' | while read -r l; do case $l in *libssl.a|*libcrypto.a|*winpr-tools*) ;; *) m "$l";; esac; done | sed '1s/^/-Wl,--start-group /;$s/$/ -lssl -lcrypto -Wl,--end-group/') \
  -Wl,--gc-sections -Wl,--exclude-libs,ALL -Wl,--no-undefined -Wl,--error-limit=0 -Wl,-z,max-page-size=16384 -Wl,-soname,libuniwake-rdp.so -Wl,-s \
  -lz -llog -landroid -ljnigraphics -lOpenSLES -laaudio -lm -ldl -o "$(m "$out/libuniwake-rdp.so")"
ls -l "$out/libuniwake-rdp.so"

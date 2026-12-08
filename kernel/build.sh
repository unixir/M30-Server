#!/usr/bin/env bash
# Builds the Docker-enabled kernel inside a Linux container. Run from the repo root on the PC:
#   docker run --rm -v "$PWD/kernel:/k" -w /k ubuntu:20.04 bash build.sh
# Input:  kernel/SM-M205F_*_Opensource.zip (or an already extracted kernel/src), kernel/m30.config, kernel/docker.config
# Output: kernel/out/Image, kernel/out/check-config.txt
set -euo pipefail
apt-get update -qq && apt-get install -y -qq build-essential git bc bison flex python2 python3 libssl-dev cpio kmod curl unzip lz4 >/dev/null

# Samsung ships zip -> Kernel.tar.gz -> source tree. Extract once.
if [ ! -f src/Makefile ]; then
  mkdir -p src out/unz
  unzip -oq /k/SM-*Opensource*.zip -d out/unz
  tar -xf "$(find out/unz -name 'Kernel*.tar.gz' | head -1)" -C src
  # shortcut: assumes the tarball holds the tree directly or in one wrapper dir; check src/ by hand if the build can't find Makefile.
  [ -f src/Makefile ] || { w=$(dirname "$(find src -maxdepth 2 -name Makefile | head -1)"); mv "$w"/* src/; }
  rm -rf out/unz
fi

# Google's prebuilt GCC 4.9 (what Samsung's README uses for Android 10 kernels).
TC=/k/out/toolchain
[ -d "$TC" ] || git clone --depth 1 -b android-10.0.0_r47 \
  https://android.googlesource.com/platform/prebuilts/gcc/linux-x86/aarch64/aarch64-linux-android-4.9 "$TC"

cd /k/src
export ARCH=arm64 CROSS_COMPILE=$TC/bin/aarch64-linux-android- ANDROID_MAJOR_VERSION=q PLATFORM_VERSION=10
mkdir -p /k/out/obj
# Start from the running phone's own config, not a defconfig (the source is the M205F's, not the M305F's).
cp /k/m30.config /k/out/obj/.config
./scripts/kconfig/merge_config.sh -m -O /k/out/obj /k/out/obj/.config /k/docker.config
make O=/k/out/obj olddefconfig
make O=/k/out/obj -j"$(nproc)" Image
cp /k/out/obj/arch/arm64/boot/Image /k/out/Image

# Verify with Docker's own checker.
curl -fsSL https://raw.githubusercontent.com/moby/moby/master/contrib/check-config.sh -o /k/out/check-config.sh
bash /k/out/check-config.sh /k/out/obj/.config | tee /k/out/check-config.txt
echo "Kernel image: kernel/out/Image"

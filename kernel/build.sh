#!/usr/bin/env bash
# Builds the Docker-enabled kernel inside a Linux container (run from the repo root on the PC):
#   docker run --rm -v "$PWD/kernel:/k" -w /k ubuntu:20.04 bash build.sh
# Expects Samsung's SM-M305F kernel source extracted to kernel/src (from opensource.samsung.com).
set -euo pipefail
apt-get update -qq && apt-get install -y -qq git bc bison flex make python2 python3 libssl-dev cpio kmod curl >/dev/null

# Google's official prebuilt GCC 4.9 (what Samsung's README uses for Android 10 kernels).
TC=/k/out/toolchain
[ -d "$TC" ] || git clone --depth 1 -b android-10.0.0_r47 \
  https://android.googlesource.com/platform/prebuilts/gcc/linux-x86/aarch64/aarch64-linux-android-4.9 "$TC"

cd /k/src
DEFCONFIG=$(cd arch/arm64/configs && ls | grep -i m30 | head -1)
echo "Using defconfig: $DEFCONFIG"
export ARCH=arm64 CROSS_COMPILE=$TC/bin/aarch64-linux-android- ANDROID_MAJOR_VERSION=q PLATFORM_VERSION=10
make O=/k/out/obj "$DEFCONFIG"
./scripts/kconfig/merge_config.sh -m -O /k/out/obj /k/out/obj/.config /k/docker.config
make O=/k/out/obj olddefconfig
make O=/k/out/obj -j"$(nproc)"
cp /k/out/obj/arch/arm64/boot/Image /k/out/Image

# Verify with Docker's own checker.
curl -fsSL https://raw.githubusercontent.com/moby/moby/master/contrib/check-config.sh -o /k/out/check-config.sh
bash /k/out/check-config.sh /k/out/obj/.config | tee /k/out/check-config.txt
echo "Kernel image: kernel/out/Image"

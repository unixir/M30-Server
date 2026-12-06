#!/system/bin/sh
# Magisk late-start service (/data/adb/service.d/m30-boot.sh): turns the rooted Android into a
# headless host and boots the Debian chroot, which runs sshd + Docker.
D=/data/debian
until [ "$(getprop sys.boot_completed)" = 1 ]; do sleep 2; done
sleep 10

# Never sleep, never doze, keep Wi-Fi up with the screen off.
echo m30cloud > /sys/power/wake_lock
dumpsys deviceidle disable >/dev/null 2>&1
settings put global wifi_sleep_policy 2
settings put global stay_on_while_plugged_in 7
svc power stayon true

mnt() { mountpoint -q "$2" || mount "$@"; }
mnt -t proc proc $D/proc
mnt -t sysfs sys $D/sys
mnt -o bind /dev $D/dev
mnt -t devpts -o gid=5,mode=620,newinstance devpts $D/dev/pts
mnt -t tmpfs tmpfs $D/dev/shm
mnt -t tmpfs tmpfs $D/run
mnt -o bind /data/srv $D/srv
# Docker wants the classic cgroup v1 layout under /sys/fs/cgroup.
mnt -t tmpfs -o mode=755 cgroup $D/sys/fs/cgroup
for c in cpu cpuacct cpuset memory devices freezer pids blkio hugetlb; do
  grep -qw "$c" /proc/cgroups || continue
  mkdir -p $D/sys/fs/cgroup/$c
  mountpoint -q $D/sys/fs/cgroup/$c || mount -t cgroup -o $c cgroup $D/sys/fs/cgroup/$c 2>/dev/null
done
# Android's resolver isn't visible to glibc; give Debian real DNS.
printf 'nameserver 1.1.1.1\nnameserver 8.8.8.8\n' > $D/etc/resolv.conf

chroot $D /bin/bash -c '/usr/local/bin/m30-start' >> /data/srv/boot.log 2>&1 &

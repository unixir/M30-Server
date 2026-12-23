#!/system/bin/sh
# Magisk late-start service (/data/adb/service.d/m30-boot.sh): turns the rooted Android into a
# headless host and boots the Debian chroot, which runs sshd, tailscaled and m30cloud.
D=/data/debian
until [ "$(getprop sys.boot_completed)" = 1 ]; do sleep 2; done
sleep 10

# Never sleep, never doze, keep Wi-Fi up with the screen off.
echo m30cloud > /sys/power/wake_lock
dumpsys deviceidle disable >/dev/null 2>&1
settings put global wifi_sleep_policy 2
settings put global stay_on_while_plugged_in 7
svc power stayon true

# Host firewall: nothing may open a new connection to the phone over Wi-Fi/mobile data. Tailscale's own
# UDP replies are "established" and loopback is untouched, so the tailnet still works.
for i in wlan0 rmnet+; do
  iptables -C INPUT -i $i -p tcp --syn -j DROP 2>/dev/null || iptables -I INPUT 1 -i $i -p tcp --syn -j DROP
  iptables -C INPUT -i $i -p udp --dport 42069 -j DROP 2>/dev/null || iptables -I INPUT 1 -i $i -p udp --dport 42069 -j DROP
done

mnt() { for t; do :; done; mountpoint -q "$t" || mount "$@"; }  # target is the last arg
mnt -t proc proc $D/proc
mnt -t sysfs sys $D/sys
mnt -o bind /dev $D/dev
mnt -t devpts -o gid=5,mode=620,newinstance devpts $D/dev/pts
mnt -t tmpfs tmpfs $D/dev/shm
mnt -t tmpfs tmpfs $D/run
mnt -o bind /data/srv $D/srv
# Android's resolver isn't visible to glibc; give Debian real DNS.
printf 'nameserver 1.1.1.1\nnameserver 8.8.8.8\n' > $D/etc/resolv.conf

[ -f /data/adb/m30-mini.sh ] && sh /data/adb/m30-mini.sh >/dev/null 2>&1 &  # US-1 Mini; first, as m30cloud needs its key
[ -f /data/adb/m30-battery.sh ] && sh /data/adb/m30-battery.sh >/dev/null 2>&1 &  # low-battery alarm
chroot $D /bin/bash -c '/usr/local/bin/m30-start' >> /data/srv/boot.log 2>&1 &

# A tap on the quick-settings tile turned Wi-Fi off once (2026-12-18) and took the phone offline for 2 h.
while sleep 60; do
  if [ "$(settings get global airplane_mode_on)" = 1 ]; then
    cmd connectivity airplane-mode disable; echo "$(date '+%F %T') m30-boot: airplane mode was on, turned it off" >> /data/srv/boot.log
  fi
  if [ "$(settings get global wifi_on)" = 0 ]; then
    svc wifi enable; echo "$(date '+%F %T') m30-boot: Wi-Fi was off, turned it on" >> /data/srv/boot.log
  fi
done &

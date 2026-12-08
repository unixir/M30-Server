#!/system/bin/sh
# One-time setup, run on the phone as root:  su -c sh /data/local/tmp/setup-debian.sh
# Expects /data/local/tmp/debian-rootfs.tar (exported from the official debian:bookworm arm64 image).
set -e
D=/data/debian
mkdir -p $D /data/srv/m30 /data/srv/tailscale /data/srv/compose /data/srv/docker
[ -x $D/bin/bash ] || tar -xf /data/local/tmp/debian-rootfs.tar -C $D
mkdir -p $D/srv $D/dev/pts $D/dev/shm $D/run
cp /data/local/tmp/m30-start $D/usr/local/bin/m30-start && chmod 755 $D/usr/local/bin/m30-start
cp /data/local/tmp/docker-compose.yml /data/srv/compose/
mkdir -p /data/adb/service.d && cp /data/local/tmp/m30-boot.sh /data/adb/service.d/ && chmod 755 /data/adb/service.d/m30-boot.sh
sh /data/adb/service.d/m30-boot.sh &   # mounts now (it waits for boot_completed, already true)
sleep 25
chroot $D /bin/bash -s <<'IN'
set -e
export DEBIAN_FRONTEND=noninteractive PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin TMPDIR=/tmp  # Android leaks TMPDIR=/data/local/tmp
echo 'APT::Sandbox::User "root";' > /etc/apt/apt.conf.d/01android-root  # _apt has no network (gid 3003) on Android
apt-get update
apt-get install -y --no-install-recommends openssh-server docker.io docker-compose iptables ca-certificates curl procps ufw
# The kernel has no nftables; Docker must use legacy iptables.
update-alternatives --set iptables /usr/sbin/iptables-legacy
update-alternatives --set ip6tables /usr/sbin/ip6tables-legacy
mkdir -p /root/.ssh && chmod 700 /root/.ssh
sed -i 's/^#\?PasswordAuthentication.*/PasswordAuthentication no/; s/^#\?PermitRootLogin.*/PermitRootLogin prohibit-password/' /etc/ssh/sshd_config
echo m30 > /etc/hostname
IN
echo "Debian ready. Add your key to $D/root/.ssh/authorized_keys"

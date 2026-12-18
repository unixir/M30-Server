#!/system/bin/sh
# One-time setup, run on the phone as root:  su -c sh /data/local/tmp/setup-debian.sh
# Expects in /data/local/tmp (push them with adb):
#   debian-rootfs.tar   the debian:bookworm-slim arm64 layer, e.g. from Docker Hub's registry API (verify its sha256)
#   m30cloud            the arm64 binary (see deploy/deploy.sh for how it is built)
#   m30-start, m30-boot.sh, authorized_keys   (the last one is your SSH public key)
# Not re-run from scratch since the Docker removal; it follows the steps that worked by hand.
set -e
D=/data/debian
mkdir -p $D /data/srv/m30 /data/srv/tailscale
[ -x $D/bin/bash ] || tar -xf /data/local/tmp/debian-rootfs.tar -C $D
mkdir -p $D/srv $D/dev/pts $D/dev/shm $D/run
cp /data/local/tmp/m30cloud /data/local/tmp/m30-start $D/usr/local/bin/ && chmod 755 $D/usr/local/bin/m30cloud $D/usr/local/bin/m30-start
mkdir -p /data/adb/service.d && cp /data/local/tmp/m30-boot.sh /data/adb/service.d/ && chmod 755 /data/adb/service.d/m30-boot.sh
sh /data/adb/service.d/m30-boot.sh &   # mounts and firewall now (it waits for boot_completed, already true)
sleep 25
chroot $D /bin/bash -s <<'IN'
set -e
export DEBIAN_FRONTEND=noninteractive PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export TMPDIR=/tmp   # Android leaks TMPDIR=/data/local/tmp, which doesn't exist in here
mkdir -p /tmp && chmod 1777 /tmp
# apt's sandbox user has no network on Android (only group 3003 does), so run it as root.
echo 'APT::Sandbox::User "root";' > /etc/apt/apt.conf.d/01android-root
apt-get update
apt-get install -y --no-install-recommends openssh-server ca-certificates curl procps libvips-tools ffmpeg tzdata git python3 python3-venv
curl -fsSL https://pkgs.tailscale.com/stable/debian/bookworm.noarmor.gpg -o /usr/share/keyrings/tailscale-archive-keyring.gpg
echo 'deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/debian bookworm main' > /etc/apt/sources.list.d/tailscale.list
apt-get update && apt-get install -y --no-install-recommends tailscale
# The .NET 10 SDK (~660 MB): the Career C# checker and Run need only its runtime, the Code page builds projects.
curl -fsSL https://dot.net/v1/dotnet-install.sh -o /tmp/dotnet-install.sh && bash /tmp/dotnet-install.sh --channel 10.0 --install-dir /usr/local/dotnet
ln -sf /usr/local/dotnet/dotnet /usr/local/bin/dotnet
ln -sf /usr/share/zoneinfo/Asia/Kolkata /etc/localtime
echo m30 > /etc/hostname
cat > /etc/ssh/sshd_config.d/99-m30.conf <<'CONF'
ListenAddress 127.0.0.1
PermitRootLogin prohibit-password
PasswordAuthentication no
KbdInteractiveAuthentication no
MaxAuthTries 3
LoginGraceTime 20
MaxStartups 3:50:10
AllowAgentForwarding no
X11Forwarding no
CONF
mkdir -p /root/.ssh && chmod 700 /root/.ssh
IN
cp /data/local/tmp/authorized_keys $D/root/.ssh/authorized_keys && chmod 600 $D/root/.ssh/authorized_keys
echo "Debian ready. Reboot, then: adb forward tcp:2222 tcp:22 && ssh -i <key> -p 2222 root@127.0.0.1"
echo "Join the tailnet once with:  chroot $D /usr/bin/tailscale --socket=/run/tailscale/tailscaled.sock up --hostname=m30"

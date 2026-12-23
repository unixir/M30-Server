#!/system/bin/sh
# Low-battery alarm: below 20 % and not charging, a short two-tone beep every 10 s; silent as soon as the phone is
# plugged in again. Runs on the Android side (started by m30-boot.sh). Switch it off with: touch /data/srv/battery.alarm.off
B=/sys/class/power_supply/battery W=/data/adb/low-battery.wav LIMIT=20 EVERY=10
beep() {
  # 1) the sound card directly (tinyplay, if this ROM has it), 2) a notification, which plays the default sound.
  # The vibration goes along either way.
  if [ -x /vendor/bin/tinyplay ] || [ -x /system/bin/tinyplay ]; then
    tinyplay $W -D 0 -d 0 >/dev/null 2>&1 || cmd notification post -t "Battery low" m30battery "Battery $1 %: plug in the charger" >/dev/null 2>&1
  else
    cmd notification post -t "Battery low" m30battery "Battery $1 %: plug in the charger" >/dev/null 2>&1
  fi
  cmd vibrator vibrate 300 >/dev/null 2>&1
}
while true; do
  cap=$(cat $B/capacity 2>/dev/null) st=$(cat $B/status 2>/dev/null)
  case $st in Charging|Full) ;; *)
    if [ -n "$cap" ] && [ "$cap" -lt $LIMIT ] && [ ! -f /data/srv/battery.alarm.off ]; then beep "$cap"; fi ;;
  esac
  sleep $EVERY
done

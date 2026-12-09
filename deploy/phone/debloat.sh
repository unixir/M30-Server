#!/system/bin/sh
# Disables consumer apps (reversible): run as root on the phone, `sh debloat.sh [1|2]`.
#   stage 1: Facebook, Google consumer apps, Samsung stores/themes/messaging/cloud/etc.
#   stage 2: Google Play services + Play Store (the heaviest; nothing here needs them)
# Every package it disables is appended to /data/srv/debloat-disabled.txt; `sh debloat.sh undo` re-enables them all.
# NOT touched on purpose: SystemUI, launcher, Settings, phone/telephony/IMS, Knox/KG/SDHMS, Magisk, WebView, installer,
# permission controller, providers, overlays.
LOG=/data/srv/debloat-disabled.txt
STAGE1="com.facebook.appmanager com.facebook.katana com.facebook.services com.facebook.system
com.microsoft.skydrive com.opera.max.oem com.phonepe.app com.hiya.star com.eterno.shortvideos com.mobigraph.xpresso.sliceapp
com.google.android.youtube com.google.android.videos com.google.android.apps.photos com.google.android.apps.docs
com.google.android.apps.maps com.google.android.apps.tachyon com.google.android.gm com.google.android.googlequicksearchbox
com.google.android.projection.gearhead com.google.android.apps.restore com.google.android.apps.adm com.google.android.apps.turbo
com.google.android.apps.nbu.files com.google.android.feedback com.google.android.printservice.recommendation
com.google.android.marvin.talkback com.google.android.tts com.google.android.partnersetup
com.sec.android.app.samsungapps com.sec.android.widgetapp.samsungapps com.sec.android.widgetapp.webmanual
com.samsung.android.themestore com.samsung.android.themecenter com.samsung.android.stickercenter com.samsung.android.spaymini
com.sec.android.app.billing com.samsung.android.scloud com.samsung.android.mobileservice com.osp.app.signin
com.samsung.android.messaging com.samsung.android.calendar com.samsung.android.app.reminder com.samsung.android.video
com.sec.android.gallery3d com.samsung.app.newtrim com.sec.android.mimage.photoretouching com.samsung.android.app.dressroom
com.samsung.android.app.dofviewer com.samsung.android.app.social com.samsung.android.app.galaxyfinder
com.samsung.android.game.gamehome com.samsung.android.game.gametools com.samsung.android.lool
com.sec.android.daemonapp com.sec.spp.push com.samsung.android.smartswitchassistant com.sec.android.easyMover.Agent
com.samsung.android.app.assistantmenu com.samsung.android.aircommandmanager com.sec.android.easyonehand
com.samsung.android.emojiupdater com.samsung.android.app.camera.sticker.facear.preload com.samsung.android.app.camera.sticker.stamp.preload
com.sec.android.app.camerabokehservice com.samsung.android.bluelightfilter com.samsung.android.dynamiclock com.samsung.discover
com.samsung.android.smartmirroring com.samsung.android.allshare.service.fileshare com.samsung.android.allshare.service.mediashare
com.samsung.android.app.simplesharing com.samsung.android.smartfitting com.samsung.android.app.watchmanagerstub
com.samsung.ecomm.global.in com.samsung.storyservice com.samsung.android.forest com.sec.android.app.fm com.diotek.sec.lookup.dictionary
com.samsung.android.app.smartcapture com.samsung.android.beaconmanager com.samsung.android.da.daagent com.samsung.android.dqagent
com.samsung.android.app.omcagent com.sec.android.preloadinstaller com.samsung.aasaservice com.samsung.android.stickercenter"
STAGE2="com.android.vending com.google.android.gms.location.history com.google.android.gms com.google.android.gsf com.google.android.syncadapters.calendar com.google.android.syncadapters.contacts"

if [ "$1" = undo ]; then
  [ -f $LOG ] || { echo "nothing recorded in $LOG"; exit 1; }
  for p in $(sort -u $LOG); do pm enable "$p" >/dev/null 2>&1 && echo "enabled $p"; done
  : > $LOG; exit 0
fi
case "$1" in 1) LIST=$STAGE1;; 2) LIST=$STAGE2;; *) echo "usage: sh debloat.sh 1|2|undo"; exit 1;; esac
touch $LOG; n=0
for p in $LIST; do
  # only act on packages that are installed and currently enabled, so undo restores exactly what we changed
  pm list packages -e | grep -qx "package:$p" || continue
  if pm disable-user --user 0 "$p" >/dev/null 2>&1; then echo "$p" >> $LOG; am force-stop "$p" 2>/dev/null; n=$((n+1)); fi
done
echo "disabled $n packages (recorded in $LOG)"

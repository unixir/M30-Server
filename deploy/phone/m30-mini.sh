#!/system/bin/sh
# US-1 Mini: a small LLM (llama.cpp's Android build) on this phone. It runs on the Android side because the build
# needs Android's libc; the Debian chroot shares the network, so m30cloud reaches it on 127.0.0.1:8081.
# Tailscale's userspace mode hands tailnet traffic to localhost too, hence the key that only m30cloud is given.
L=/data/local/llama/llama-b13359 D=/data/srv/models
M=$D/Qwen3.5-2B-Q4_0.gguf K=$D/mini.key
umask 077
echo $$ > $D/mini.pid  # deploy.sh stops this loop by its pid
[ -s $K ] || head -c 24 /dev/urandom | base64 | tr -d '\n' > $K
# On only while $D/mini.on exists (Settings → US-1 Mini writes it): idle, the model still holds over 1 GB of memory.
# m30cloud also pauses this loop while Mini is off, which is what makes the switch work with an older copy of it.
while true; do
  if [ ! -f $D/mini.on ]; then
    pkill -x llama-server
  elif [ -f $M ] && ! pgrep -x llama-server >/dev/null; then
    # Measured 2026-12-29 (2 fast + 6 slow cores), read / write tokens a second: 2 fast cores 8.5 / 3.4, 4 threads
    # 12.1 / 4.5, 6 threads 15.3 / 5.4, 8 threads 18.3 / 5.4. nice so the web app stays quick. One chat at a time.
    # -cram: old prompts kept in RAM; the default is 8 GB, more than this phone has (it had grown to 3.3 GB).
    LD_LIBRARY_PATH=$L nice -n 10 $L/llama-server -m $M --host 127.0.0.1 --port 8081 --api-key-file $K \
      -c 8192 -t 6 -tb 8 -np 1 -cram 256 > /data/srv/mini.log 2>&1 &
  fi
  sleep 30
done

#!/system/bin/sh
# US-1 Mini: a small LLM (llama.cpp's Android build) on this phone. It runs on the Android side because the build
# needs Android's libc; the Debian chroot shares the network, so m30cloud reaches it on 127.0.0.1:8081.
# Tailscale's userspace mode hands tailnet traffic to localhost too, hence the key that only m30cloud is given.
L=/data/local/llama/llama-b13359 D=/data/srv/models
M=$D/Qwen3.5-2B-Q4_0.gguf K=$D/mini.key
umask 077
echo $$ > $D/mini.pid  # deploy.sh stops this loop by its pid
[ -s $K ] || head -c 24 /dev/urandom | base64 | tr -d '\n' > $K
while true; do
  if [ -f $M ] && ! pgrep -x llama-server >/dev/null; then
    # 4 threads = the 4 big cores; nice so the web app stays quick while it thinks. One chat at a time.
    LD_LIBRARY_PATH=$L nice -n 10 $L/llama-server -m $M --host 127.0.0.1 --port 8081 --api-key-file $K \
      -c 8192 -t 4 -np 1 > /data/srv/mini.log 2>&1 &
  fi
  sleep 30
done

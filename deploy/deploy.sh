#!/usr/bin/env bash
# Build the arm64 image on the PC and load it on the phone over SSH (Debian chroot on port 22).
#   PHONE=root@192.168.0.107 ./deploy/deploy.sh
set -euo pipefail
PHONE=${PHONE:-root@192.168.0.107}
cd "$(dirname "$0")/.."
docker buildx build --platform linux/arm64 -t m30cloud:latest --output type=docker,dest=- . | gzip -1 | \
  ssh "$PHONE" 'gunzip | docker load'
scp deploy/docker-compose.yml "$PHONE":/srv/compose/docker-compose.yml
ssh "$PHONE" 'docker-compose -f /srv/compose/docker-compose.yml up -d && docker image prune -f'
echo "Deployed. Open http://${PHONE#*@}:8080"

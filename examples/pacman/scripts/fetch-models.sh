#!/usr/bin/env bash
# Fetches the large Pac-Man inference assets (models and teacher data) from the
# assets repo. Prefers a local assets checkout, falls back to the published
# site.
#
# Env: FORCE=1 to overwrite existing files, ASSETS_URL to override the base URL.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
REPO="$(cd "$ROOT/../.." && pwd)"
LOCAL="$REPO/assets/secai/pacman"
BASE="${ASSETS_URL:-https://pancsta.github.io/assets/secai/pacman}"
DST="$ROOT/testdata/inference"
FORCE="${FORCE:-0}"

FILES=(
	"models/states-all/model.json:$DST/states-all/model.json"
	"models/states-all/model-meta.json:$DST/states-all/model-meta.json"
	"models/states-simple/model.json:$DST/states-simple/model.json"
	"models/states-simple/model-meta.json:$DST/states-simple/model-meta.json"
	"data/greedy.jsonl.gz:$DST/greedy.jsonl.gz"
	"data/greedy2.jsonl.gz:$DST/greedy2.jsonl.gz"
)

for entry in "${FILES[@]}"; do
	src="${entry%%:*}"
	dst="${entry#*:}"
	if [ "$FORCE" != 1 ] && [ -f "$dst" ]; then
		echo "ok: $dst"
		continue
	fi
	mkdir -p "$(dirname "$dst")"
	if [ -f "$LOCAL/$src" ]; then
		cp "$LOCAL/$src" "$dst"
		echo "copied: $dst"
	else
		curl -fsSL "$BASE/$src" -o "$dst"
		echo "downloaded: $dst"
	fi
done

#!/usr/bin/env bash
# Runs all four Pac-Man autopilots side by side in tmux, optionally recording
# them to a GIF.
#
# Usage: autopilot-demo.sh [run|record]
#
# Env: MAX_SECS (30), COLS (220), ROWS (16), ASSETS_DIR, GIF
set -euo pipefail

MODE="${1:-run}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
REPO="$(cd "$ROOT/../.." && pwd)"

SESSION="pacman-autopilot"
SOCKET="pacman-autopilot"
COLS="${COLS:-220}"
ROWS="${ROWS:-16}"
MAX_SECS="${MAX_SECS:-30}"
ASSETS_DIR="${ASSETS_DIR:-$REPO/assets/secai}"
GIF="${GIF:-$ASSETS_DIR/pacman-autopilot-demo.gif}"
CAST="${CAST:-/tmp/pacman-autopilot-demo.cast}"

DEMO_DIR="$ROOT/tmp-pacman-demo"
DONE_DIR="$DEMO_DIR/done"
BIN="$DEMO_DIR/pacman-demo"

MODES=(llm sys1 states-all states-simple)
TITLES=(LLM Sys1 States-All States-Simple)

tmux_demo() {
	# use an isolated server without the user's tmux config (base-index etc.)
	tmux -L "$SOCKET" -f /dev/null "$@"
}

cleanup() {
	tmux_demo kill-server 2>/dev/null || true
}

# install_agg downloads the prebuilt agg binary when missing.
install_agg() {
	local cache bin
	cache="$HOME/.cache/pacman-demo"
	bin="$cache/agg"
	if [ ! -x "$bin" ]; then
		mkdir -p "$cache"
		curl -fsSL \
			https://github.com/asciinema/agg/releases/download/v1.9.0/agg-x86_64-unknown-linux-gnu \
			-o "$bin"
		chmod +x "$bin"
	fi
	echo "$bin"
}

# runner writes a per-pane wrapper that plays one game. The TUI stays on the
# final board, so the pane never reflows before the recording ends.
runner() {
	local mode=$1
	local path="$DEMO_DIR/run-$mode.sh"
	cat >"$path" <<EOF
#!/usr/bin/env bash
cd "$ROOT"
"$BIN" --config config.kdl --autopilot $mode \
	--done-file "$DONE_DIR/$mode" \
	--dir "$DEMO_DIR/$mode" 2>"$DEMO_DIR/$mode.err"
# only reached if the TUI exited early
exec sleep 3600
EOF
	chmod +x "$path"
	echo "$path"
}

start_session() {
	tmux_demo new-session -d -s "$SESSION" -x "$COLS" -y "$ROWS" \
		"$(runner llm)"
	for mode in sys1 states-all states-simple; do
		tmux_demo split-window -h -t "$SESSION" "$(runner "$mode")"
	done
	tmux_demo select-layout -t "$SESSION" even-horizontal
	tmux_demo set-option -g status off
	tmux_demo set-option -w -t "$SESSION" pane-border-status top
	tmux_demo set-option -w -t "$SESSION" pane-border-format " #{pane_title} "
	for i in "${!MODES[@]}"; do
		tmux_demo select-pane -t "$SESSION:0.$i" -T "${TITLES[$i]}"
	done
}

case "$MODE" in
run)
	(cd "$ROOT" && go build -o "$BIN" ./cmd)
	mkdir -p "$DONE_DIR"
	tmux_demo kill-server 2>/dev/null || true
	start_session
	echo "attaching to tmux session $SESSION (detach: ctrl-b d)"
	tmux_demo attach -t "$SESSION"
	echo "session still running, stop with: tmux -L $SOCKET kill-server"
	;;
record)
	(cd "$ROOT" && go build -o "$BIN" ./cmd)
	rm -rf "$DONE_DIR"
	mkdir -p "$DONE_DIR"
	tmux_demo kill-server 2>/dev/null || true
	trap cleanup EXIT

	start_session
	asciinema rec --headless --overwrite --window-size "${COLS}x${ROWS}" \
		--idle-time-limit 1 --command "tmux -L $SOCKET attach -t $SESSION" \
		"$CAST" &
	rec_pid=$!

	# record until all games end or MAX_SECS elapses
	deadline=$((SECONDS + MAX_SECS))
	while [ "$SECONDS" -lt "$deadline" ]; do
		if [ "$(find "$DONE_DIR" -type f | wc -l)" -ge 4 ]; then
			break
		fi
		sleep 0.2
	done
	sleep 1
	# stop the recorder before tearing down tmux, so the GIF doesn't end on the
	# restored shell screen
	kill -INT "$rec_pid" 2>/dev/null || true
	wait "$rec_pid" 2>/dev/null || true
	tmux_demo kill-server 2>/dev/null || true

	# drop the terminal teardown at the end (idle-time-limit shrinks the cast)
	mkdir -p "$ASSETS_DIR"
	"$(install_agg)" --font-family "Liberation Mono" --font-size 14 \
		--select "..96%" --last-frame-duration 3 "$CAST" "$GIF"
	echo "gif: $GIF"
	;;
*)
	echo "usage: $0 [run|record]" >&2
	exit 1
	;;
esac

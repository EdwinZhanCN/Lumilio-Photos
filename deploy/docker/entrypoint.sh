#!/bin/sh
# The image's entrypoint: make the two data bind mounts writable by the app
# user (uid 10001), then run the command as that user. A bind mount owned by
# the host user is handed to app with chown; if that is not possible the
# container stops with the path to fix.
set -eu

prepare() {
	target=$1
	label=$2
	mode=$3
	mkdir -p "$target"
	if ! gosu app test -w "$target"; then
		chown app:app "$target" 2>/dev/null || true
	fi
	if ! gosu app test -w "$target"; then
		echo "lumilio: the $label directory $target is not writable by container uid 10001; fix the bind mount's owner or permissions" >&2
		exit 1
	fi
	if [ -n "$mode" ]; then
		chmod "$mode" "$target"
	fi
}

prepare /data/storage "media storage" ""
prepare /data/app-state "application state" 0700

exec gosu app "$@"

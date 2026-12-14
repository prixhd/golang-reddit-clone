#!/usr/bin/env bash
set -euo pipefail

release_id="${1:?release id is required}"
service_user="${2:?service user is required}"

if [[ ! "$release_id" =~ ^[0-9a-f]{40}$ ]]; then
	printf '%s\n' "invalid release id" >&2
	exit 1
fi

if [[ ! "$service_user" =~ ^[a-z_][a-z0-9_-]*\$?$ ]]; then
	printf '%s\n' "invalid service user" >&2
	exit 1
fi

base=/opt/redditclone
archive="/tmp/redditclone-$release_id.tar.gz"
release="$base/releases/$release_id"
previous_release="$(readlink -f "$base/current" 2>/dev/null || true)"

mkdir -p "$release"
tar -xzf "$archive" -C "$release"
rm -f "$archive"
ln -sfn "$release" "$base/current"

if ! sudo systemctl restart "redditclone@$service_user.service"; then
	if [[ -n "$previous_release" ]]; then
		ln -sfn "$previous_release" "$base/current"
		sudo systemctl restart "redditclone@$service_user.service" || true
	fi
	exit 1
fi

if ! curl --fail --silent --show-error --max-time 10 http://127.0.0.1:8080/ >/dev/null; then
	if [[ -n "$previous_release" ]]; then
		ln -sfn "$previous_release" "$base/current"
		sudo systemctl restart "redditclone@$service_user.service" || true
	fi
	exit 1
fi

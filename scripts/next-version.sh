#!/bin/sh
# Prints the version that follows the newest vX.Y.Z tag.
# Usage: scripts/next-version.sh major|minor|patch
set -eu

latest=$(git tag --list 'v*' --sort=-version:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
latest=${latest:-v0.0.0}

IFS=. read -r major minor patch <<EOF
${latest#v}
EOF

case ${1:-} in
major) echo "v$((major + 1)).0.0" ;;
minor) echo "v$major.$((minor + 1)).0" ;;
patch) echo "v$major.$minor.$((patch + 1))" ;;
*)
	echo "Usage: $0 major|minor|patch" >&2
	exit 1
	;;
esac

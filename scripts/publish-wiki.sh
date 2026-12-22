#!/bin/sh
# Replaces the pages of the GitHub wiki with those in docs.
# Usage: scripts/publish-wiki.sh [wiki repository URL]
set -eu

url=${1:-https://github.com/thelosmos/LabelHop.wiki.git}
docs=$(cd "$(dirname "$0")/../docs" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if ! git clone --quiet --depth 1 "$url" "$work/wiki"; then
	echo "Cannot open the wiki. Turn it on in the repository settings and save a first page, then try again." >&2
	exit 1
fi
cd "$work/wiki"
git rm --quiet --ignore-unmatch -- '*.md'

# Wiki links have no .md extension.
for page in "$docs"/*.md; do
	sed -E 's/\]\(([A-Za-z0-9-]+)\.md(#[^)]*)?\)/](\1\2)/g' "$page" > "$(basename "$page")"
done

git add --all
if git diff --cached --quiet; then
	echo "The wiki is up to date."
	exit 0
fi
git commit --quiet --message "Update from docs"
git push --quiet
echo "Published."

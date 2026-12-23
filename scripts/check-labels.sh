#!/bin/sh
# Labels a pull request by its branch and files, then checks its labels.
# The Labels workflow runs this and sets the variables used below.
set -eu

: "${GITHUB_REPOSITORY:?}" "${PULL:?}" "${BRANCH:?}" "${ACTION:?}" "${CAN_LABEL:?}"

kinds='bug|enhancement|documentation|maintenance|security'

current_labels() {
	gh api "repos/$GITHUB_REPOSITORY/issues/$PULL/labels" --jq '.[].name'
}

add_label() {
	echo "Adding the label $1"
	gh api "repos/$GITHUB_REPOSITORY/issues/$PULL/labels" -f "labels[]=$1" --silent
}

# has_kind reports whether the labels in $1 name a kind of change.
has_kind() {
	echo "$1" | grep -qxE "$kinds"
}

labels=$(current_labels)

# A kind that is already there was chosen by someone, so it stays.
if [ "$CAN_LABEL" = true ] && [ "$ACTION" != unlabeled ] && ! has_kind "$labels"; then
	case $BRANCH in
	feature/*) add_label enhancement ;;
	fix/*) add_label bug ;;
	docs/*) add_label documentation ;;
	chore/*) add_label maintenance ;;
	security/*) add_label security ;;
	esac
fi

# Only a new or updated pull request can touch other parts than before.
if [ "$CAN_LABEL" = true ] && [ "$ACTION" != unlabeled ] && [ "$ACTION" != labeled ]; then
	files=$(gh api --paginate "repos/$GITHUB_REPOSITORY/pulls/$PULL/files" --jq '.[].filename')
	if echo "$files" | grep -qE '^(internal/hub|examples/gateway)/'; then
		add_label 'area: hub'
	fi
	if echo "$files" | grep -qE '^(internal/agent|examples/remote)/'; then
		add_label 'area: agent'
	fi
fi

labels=$(current_labels)
echo "Labels:"
echo "$labels"

if ! has_kind "$labels"; then
	echo "::error::Add a label for the kind of change: bug, enhancement, documentation, maintenance or security."
	exit 1
fi
if [ "$(echo "$labels" | grep -cxE 'release: (major|minor|patch)')" -gt 1 ]; then
	echo "::error::Keep only one release label."
	exit 1
fi

# Contributing

Changes reach `main` through pull requests. Labels say what kind of change each one is, and whether merging it publishes a new version.

## Make a change

1. Start a branch from `main`. Its prefix decides the label:

   | Branch | Label |
   |---|---|
   | `feature/…` | `enhancement` |
   | `fix/…` | `bug` |
   | `docs/…` | `documentation` |
   | `chore/…` | `maintenance` |
   | `security/…` | `security` |

2. Open a pull request. The label is added for you, along with `area: hub` or `area: agent` if those parts changed. You can correct the labels at any time. If you work from a fork, a maintainer adds them.
3. Wait for the checks. They run the tests, build the image, and make sure that the pull request has a kind and no more than one release label.
4. Squash and merge, then delete the branch. The pull request's title becomes a line in the release notes, so write it for the people who read those.

Add `breaking` if users have to change something when they upgrade.

## Publish a version

Add one of these labels to a pull request before you merge it:

| Label | Use it when the release contains | Example |
|---|---|---|
| `release: patch` | only fixes and small improvements | 1.4.2 to 1.4.3 |
| `release: minor` | new features that break nothing | 1.4.2 to 1.5.0 |
| `release: major` | a breaking change | 1.4.2 to 2.0.0 |

Merging then runs the tests, publishes the container image for Intel/AMD and ARM machines, and creates a GitHub release with the next version number. The image is `ghcr.io/thelosmos/labelhop`, tagged with the version and `latest`.

Every release belongs to the pull request that published it. If PR #12 publishes 1.5.0, the release is titled "v1.5.0 (PR #12)" and links to it, and the image also gets the tag `pr-12`. Commits pushed straight to `main` never publish a version.

A release contains everything merged since the previous one, so choose the label for the biggest change among them. Its notes list each pull request under a heading that comes from its label.

A pull request without a release label is merged and waits for the next release.

If you forget the label, add it to the merged pull request. Then open the Release run for that merge on the Actions tab and choose "Re-run all jobs". Do this before anything else is merged. If a release fails halfway, re-run it the same way.

The first release starts from 0.0.0, so `release: minor` makes it 0.1.0.

## Issues

The bug and feature forms add `bug` and `enhancement`. GitHub's other labels, such as `question`, `duplicate` and `wontfix`, are for sorting issues and have no effect on releases.

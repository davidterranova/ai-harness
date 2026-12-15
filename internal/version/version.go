// Package version holds the engine version, shown by `harness version` and in every run footer.
package version

// Version is the harness release. Onboarded repositories pin the runner image of this version
// (git.cbx95.kitesize.fr/ai-bot/harness-runner:<Version>); the cut workflow changes it in a release pull request, and
// merging that into main tags it and publishes the release (.gitea/workflows/cut.yaml, release.yaml, image.yaml,
// docs/releases.md).
const Version = "v0.14.1"

// Package version holds the engine version, shown by `harness version` and in every run footer.
package version

// Version is the harness release. Onboarded repositories pin the runner image of this version
// (git.cbx95.kitesize.fr/ai-bot/harness-runner:<Version>); merging a change to Version into main tags it and publishes the release
// (.gitea/workflows/release.yaml, docs/releases.md).
const Version = "v0.12.0"

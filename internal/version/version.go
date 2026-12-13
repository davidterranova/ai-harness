// Package version holds the engine version, shown by `harness version` and in every run footer.
package version

// Version is the harness release. Onboarded repositories pin the runner image of this version
// (git.cbx95.kitesize.fr/ai-bot/harness-runner:<Version>); a v* git tag publishes it.
const Version = "v0.10.0"

package main

import (
	"flag"
	"fmt"
)

// removedFlags declares flags that a release removed, so that passing one fails with why and
// where to read about it, instead of flag's bare "flag provided but not defined". Call check after
// Parse.
func removedFlags(fs *flag.FlagSet, why string, names ...string) (check func() error) {
	for _, n := range names {
		fs.Func(n, "removed: "+why, func(string) error { return nil })
	}
	return func() error {
		var err error
		fs.Visit(func(f *flag.Flag) {
			for _, n := range names {
				if err == nil && f.Name == n {
					err = fmt.Errorf("--%s was removed: %s (see docs/releases.md)", n, why)
				}
			}
		})
		return err
	}
}

// noRegistry is why the registry flags went (Inc 10).
const noRegistry = "ai-harness keeps no registry of the repositories that use it; this command covers FORGE_REPO only"

// noRegistryUpgrade is why `harness upgrade --all` and its --registry went (Inc 10).
const noRegistryUpgrade = "ai-harness keeps no registry of the repositories that use it; upgrade each repository with harness upgrade <owner>/<repository>"

// noRegistryOnboard is why `harness onboard --registry` went (Inc 10).
const noRegistryOnboard = "ai-harness keeps no registry of the repositories that use it; onboarding writes nothing outside the target repository"

// noToolchain is why `harness onboard --toolchain` went (Inc 11): the harness is installed on the
// repository's own runner, so there is no image variant.
const noToolchain = "there is no runner image to choose a variant of: the toolchain is the repository's own, from its runner, --agent-container or --setup"

// noRegistryUser is why `harness onboard --registry-user` went (Inc 11).
const noRegistryUser = "onboarded repositories no longer pull a runner image, so they need no registry token"

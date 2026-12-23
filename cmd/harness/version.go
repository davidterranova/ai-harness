package main

import "git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"

// Version is the harness release (see the version package), without the commit of a stamped build: the
// release that onboard, upgrade and onboard-request install, pin and render. `harness version` and the run
// footer name the build version (version.Build) instead.
const Version = version.Version

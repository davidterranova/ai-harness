package dispatch

import (
	"reflect"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// NFR-1 of #693: what holds dispatch's Forge cannot merge, since the merge is a role of its own.
func TestForgeLeavesOutTheMergeRole(t *testing.T) {
	port, merges := reflect.TypeFor[Forge](), reflect.TypeFor[forge.Merges]()
	for i := range merges.NumMethod() {
		name := merges.Method(i).Name
		if _, ok := port.MethodByName(name); ok {
			t.Errorf("dispatch.Forge has %s, a method of forge.Merges", name)
		}
	}
}

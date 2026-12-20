package agent

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The sizes the refiner gives a ticket (`SIZE:`), smallest first.
const (
	SizeSmall  = "small"
	SizeMedium = "medium"
	SizeLarge  = "large"
)

// Sizes are the ticket sizes, smallest first.
var Sizes = []string{SizeSmall, SizeMedium, SizeLarge}

// designedSuffix marks the cell of a ticket whose description holds a design.
const designedSuffix = "_designed"

// Cells are the keys of a `model_by_size` map, in the order a report lists them: each size, then the
// same size for a ticket with a design.
var Cells = func() []string {
	out := make([]string, 0, 2*len(Sizes))
	for _, s := range Sizes {
		out = append(out, s, s+designedSuffix)
	}
	return out
}()

// IsSize reports whether s is one of Sizes, exactly.
func IsSize(s string) bool { return slices.Contains(Sizes, s) }

// CellName is the `model_by_size` key of a ticket of that size, with a design or not.
func CellName(size string, designed bool) string {
	if designed {
		return size + designedSuffix
	}
	return size
}

// Cell is one entry of an agent's `model_by_size`: the model id it runs on, and its effort, empty to
// keep the agent's.
type Cell struct {
	Model  string
	Effort string
}

// cellFile is one entry of `model_by_size` as written: Model is an alias or a model id.
type cellFile struct {
	Model  string `yaml:"model"`
	Effort string `yaml:"effort"`
}

// buildCells checks an agent's `model_by_size` and resolves its models against aliases. Only an agent
// that opens a pull request or reviews may carry one. The errors name the key.
func buildCells(cells map[string]cellFile, a Agent, aliases map[string]string) (map[string]Cell, error) {
	if len(cells) == 0 {
		return nil, nil
	}
	if !a.CanOpenPR && !a.CanReview {
		return nil, errors.New("model_by_size: only an agent that opens a pull request or reviews (can.open_pr or can.review) may choose its model by ticket size")
	}
	out := map[string]Cell{}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(cells)) {
		c := cells[key]
		if !slices.Contains(Cells, key) {
			errs = append(errs, fmt.Errorf("model_by_size.%s: unknown key (want %s)", key, strings.Join(Cells, ", ")))
			continue
		}
		if c.Model == "" {
			errs = append(errs, fmt.Errorf("model_by_size.%s.model: a cell must name a model", key))
			continue
		}
		id, err := resolveModel(c.Model, aliases)
		if err != nil {
			errs = append(errs, fmt.Errorf("model_by_size.%s.model: %w", key, err))
			continue
		}
		if err := CheckEffort(c.Effort); err != nil {
			errs = append(errs, fmt.Errorf("model_by_size.%s.%w", key, err))
			continue
		}
		out[key] = Cell{Model: id, Effort: c.Effort}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// Sized returns the agent with the model and effort of the cell of a ticket of that size, with a
// design or not, and true; the agent as it is and false when the size is not one of Sizes or its cell
// is not listed. A designed ticket takes only its `<size>_designed` cell, never the `<size>` one.
func (a Agent) Sized(size string, designed bool) (Agent, bool) {
	if !IsSize(size) {
		return a, false
	}
	c, ok := a.BySize[CellName(size, designed)]
	if !ok {
		return a, false
	}
	a.Model = c.Model
	if c.Effort != "" {
		a.Effort = c.Effort
	}
	return a, true
}

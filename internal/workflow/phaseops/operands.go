package phaseops

import (
	"path/filepath"
	"slices"

	"github.com/mihakrumpestar/panix/internal/runtimevars"
	"github.com/pkg/errors"
)

// ExpandFlags names the config field on expansion errors. Each caller chooses
// the variables it supplies and which expanded operands it must check.
func ExpandFlags(field string, flags []string, vars runtimevars.Vars) ([]string, error) {
	expanded, err := vars.ExpandList(flags)

	return expanded, errors.Wrap(err, field)
}

// CommandInvokes reports whether command runs the named executable at any
// position, through a wrapper such as env(1) or an absolute path.
func CommandInvokes(command []string, name string) bool {
	return slices.ContainsFunc(command, func(element string) bool {
		return filepath.Base(element) == name
	})
}

// RequireExpandedOperand rejects a flag list that dropped an operand panix
// expanded into it, so a built-in command never silently acts on a default
// profile or an empty installable.
func RequireExpandedOperand(field, placeholder string, flags []string, value string) error {
	if slices.Contains(flags, value) {
		return nil
	}

	return errors.Errorf("%s dropped %s: the built-in command needs that operand", field, placeholder)
}

//go:build ignore

// themestable_gen prints the built-in themes table consumed by
// docs/src/content/docs/configuration/themes.mdx. Run via task generate.
package main

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/mihakrumpestar/panix/internal/config/theme"
)

func main() {
	if err := printTable(); err != nil {
		fmt.Fprintf(os.Stderr, "themestable: %v\n", err)
		os.Exit(1)
	}
}

// printTable writes the table byte-stably: panix first as the default, then
// the remaining themes sorted alphabetically, each row showing its mode
// (dark or light) exactly as the theme declares it.
func printTable() error {
	out := os.Stdout

	if _, err := fmt.Fprintln(out, "| Name | Terminal background |"); err != nil {
		return err
	}

	if _, err := fmt.Fprintln(out, "|------|---------------------|"); err != nil {
		return err
	}

	modes := theme.BuiltinThemeModes()

	defaultName := theme.DefaultName

	if _, err := fmt.Fprintf(out, "| `%s` | %s (default) |\n", defaultName, modes[defaultName]); err != nil {
		return err
	}

	names := slices.DeleteFunc(slices.Sorted(maps.Keys(modes)), func(name string) bool {
		return name == defaultName
	})

	for _, name := range names {
		if _, err := fmt.Fprintf(out, "| `%s` | %s |\n", name, modes[name]); err != nil {
			return err
		}
	}

	return nil
}

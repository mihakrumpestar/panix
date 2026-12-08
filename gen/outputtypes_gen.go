//go:build ignore

// outputtypes_gen prints the output type table consumed by README.md and
// docs/src/content/docs/configuration/output-types.mdx. Run via task generate.
package main

import (
	"fmt"
	"os"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
)

func main() {
	if err := printTable(); err != nil {
		fmt.Fprintf(os.Stderr, "outputtypes: %v\n", err)
		os.Exit(1)
	}
}

// printTable writes the table byte-stably: rows come from
// installable.OutputTypeTable in DocOrder, and Deploys/Activation print
// as-is (Deploys already holds its markdown link).
func printTable() error {
	const header = "| Type | Deploys | Activation |\n" +
		"|------|---------|------------|\n"

	out := os.Stdout
	if _, err := fmt.Fprint(out, header); err != nil {
		return err
	}

	for _, row := range installable.OutputTypeTable() {
		if _, err := fmt.Fprintf(out, "| `%s` | %s | %s |\n", row.Type, row.Deploys, row.Activation); err != nil {
			return err
		}
	}

	return nil
}

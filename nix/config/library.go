package nixconfig

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"

	"github.com/mihakrumpestar/panix"
)

const pinnedLibraryMissing = "pinned nixpkgs.lib is not in the local Nix store; " +
	"enter devenv shell from the matching Panix checkout, or use the Nix package"

// Set by the Nix package's linker flags to retain the exact nixpkgs.lib store reference.
var packagedLibDir string

func resolveLibraryDir(ctx context.Context) (string, error) {
	if packagedLibDir != "" {
		err := checkLibraryDir(packagedLibDir)
		if err != nil {
			return "", errors.Wrap(err, "packaged nixpkgs.lib is unavailable")
		}

		return packagedLibDir, nil
	}

	sourceDir, err := pinnedSourceDir(ctx)
	if err != nil {
		return "", err
	}

	libDir := filepath.Join(sourceDir, "lib")

	err = checkLibraryDir(libDir)
	if err != nil {
		return "", errors.Wrap(err, pinnedLibraryMissing)
	}

	return libDir, nil
}

func pinnedSourceDir(ctx context.Context) (string, error) {
	narHash, err := lockedNixpkgsNARHash()
	if err != nil {
		return "", err
	}

	// Calculate the fixed-output source path without consulting or populating the store.
	cmd := exec.CommandContext(ctx, "nix-store", //nolint:gosec // Fixed command using the hash from the embedded lock.
		"--store", "dummy://", "--print-fixed-path", "--recursive", "sha256", narHash, "source")

	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}

		return "", errors.Wrap(err, "compute pinned nixpkgs source path with nix-store")
	}

	return strings.TrimSpace(string(output)), nil
}

func lockedNixpkgsNARHash() (string, error) {
	var lock struct {
		Root  string `json:"root"`
		Nodes map[string]struct {
			Inputs map[string]json.RawMessage `json:"inputs"`
			Locked struct {
				NARHash string `json:"narHash"`
			} `json:"locked"`
		} `json:"nodes"`
	}

	err := json.Unmarshal([]byte(panix.FlakeLock()), &lock)
	if err != nil {
		return "", errors.Wrap(err, "parse embedded flake.lock")
	}

	input, ok := lock.Nodes[lock.Root].Inputs["nixpkgs"]
	if !ok {
		return "", errors.New("embedded flake.lock has no root nixpkgs input")
	}

	var nodeID string

	err = json.Unmarshal(input, &nodeID)
	if err != nil {
		return "", errors.Wrap(err, "embedded flake.lock root nixpkgs input must directly name a node")
	}

	narHash := lock.Nodes[nodeID].Locked.NARHash
	if !strings.HasPrefix(narHash, "sha256-") {
		return "", errors.New("embedded flake.lock has no SHA-256 NAR hash for the root nixpkgs input")
	}

	return narHash, nil
}

func checkLibraryDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.Errorf("nixpkgs.lib directory %q is not an absolute path", dir)
	}

	path := filepath.Join(dir, "default.nix")

	info, err := os.Stat(path)
	if err != nil {
		return errors.Wrap(err, "stat nixpkgs.lib entry point")
	}

	if !info.Mode().IsRegular() {
		return errors.Errorf("nixpkgs.lib entry point %q is not a regular file", path)
	}

	file, err := os.Open(path) //nolint:gosec // Only opens the checked entry point in the selected library.
	if err != nil {
		return errors.Wrap(err, "open nixpkgs.lib entry point")
	}

	return errors.Wrap(file.Close(), "close nixpkgs.lib entry point")
}

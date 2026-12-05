package main

import (
	"strings"
	"testing"
)

const (
	helloStorePath   = "/nix/store/w2y44l5pvh6m8qk0abcd1234efgh5678-hello-2.12.1/bin/hello"
	nixProbeSplitter = "\n---\n"

	// Use synthetic bytes to exercise exact comparisons without the real fixture.
	secretLandingWantContent = "landing-secret-content\n"
)

type verifierCase struct {
	name        string
	output      string
	errContains []string // Empty for success.
}

func runVerifierCases(t *testing.T, verify func(string) error, cases []verifierCase) {
	t.Helper()

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := verify(testCase.output)
			if len(testCase.errContains) == 0 {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}

				return
			}

			if err == nil {
				t.Fatal("expected an error, got nil")
			}

			for _, want := range testCase.errContains {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestVerifyNixAbsentOutput(t *testing.T) {
	t.Parallel()

	runVerifierCases(t, verifyNixAbsentOutput, []verifierCase{
		{
			name:   "no nix binary and no /nix tree",
			output: nixBinAbsentMarker + "\n" + nixDirAbsentMarker,
		},
		{
			name:        "nix binary present",
			output:      nixBinPresentMarker + "\n" + nixDirAbsentMarker,
			errContains: []string{nixBinPresentMarker},
		},
		{
			name:        "nix tree present",
			output:      nixBinAbsentMarker + "\n" + nixDirPresentMarker,
			errContains: []string{nixDirPresentMarker},
		},
		{
			name:        "both markers missing",
			output:      "probe output without any marker",
			errContains: []string{nixBinAbsentMarker, nixDirAbsentMarker},
		},
	})
}

func TestVerifyNixInstalledOutput(t *testing.T) {
	t.Parallel()

	runVerifierCases(t, verifyNixInstalledOutput, []verifierCase{
		{
			name:   "nix runs and hello resolves into the store",
			output: nixBinOKMarker + nixProbeSplitter + helloStorePath,
		},
		{
			name:        "nix version probe failed",
			output:      nixBinMissingMarker + nixProbeSplitter + helloStorePath,
			errContains: []string{nixBinOKMarker},
		},
		{
			name:        "hello not in the nix store",
			output:      nixBinOKMarker + nixProbeSplitter + "/run/system-manager/sw/bin/hello",
			errContains: []string{nixStorePathPrefix},
		},
		{
			name:        "hello path empty",
			output:      nixBinOKMarker + nixProbeSplitter,
			errContains: []string{nixStorePathPrefix},
		},
	})
}

// The probe appends the separator and marker immediately after the cat bytes.
func secretLandingProbe(plainSection, mntMarker string) string {
	return plainSection + "---\n" + mntMarker + "\n"
}

func TestVerifySecretLandingOutput(t *testing.T) {
	t.Parallel()

	verify := func(output string) error { return verifySecretLandingOutput(output, secretLandingWantContent) }
	runVerifierCases(t, verify, []verifierCase{
		{
			name:   "secret on the live root only",
			output: secretLandingProbe(secretLandingWantContent, secretLandingMntAbsentMarker),
		},
		{
			name:        "secret redirected under the bootstrapping root",
			output:      secretLandingProbe(secretLandingPlainMissingMarker+"\n", secretLandingMntPresentMarker),
			errContains: []string{secretLandingMntPresentMarker},
		},
		{
			name:        "secret missing on the live root",
			output:      secretLandingProbe(secretLandingPlainMissingMarker+"\n", secretLandingMntAbsentMarker),
			errContains: []string{secretLandingPlainMissingMarker},
		},
		{
			name:        "content mismatch on the live root",
			output:      secretLandingProbe("wrong-content\n", secretLandingMntAbsentMarker),
			errContains: []string{"content mismatch"},
		},
		{
			name:        "extra leading newline in secret bytes",
			output:      secretLandingProbe("\n"+secretLandingWantContent, secretLandingMntAbsentMarker),
			errContains: []string{"content mismatch"},
		},
		{
			name:        "mnt probe markers missing",
			output:      secretLandingProbe(secretLandingWantContent, "probe output without any marker"),
			errContains: []string{secretLandingMntAbsentMarker},
		},
		{
			name:        "probe sections missing",
			output:      "output without the separator line",
			errContains: []string{"secret landing probe output"},
		},
	})
}

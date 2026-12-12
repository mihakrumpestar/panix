package config

import (
	"time"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/jsonerror"
	"github.com/mihakrumpestar/panix/pkg/nixver"
)

// Config holds the resolved deployment and live workflow state recorded in snapshots.
type Config struct {
	Nix *nixver.Info `json:"nix,omitzero"`

	Snapshot Snapshot      `json:"snapshot"`
	Phases   []phase.Phase `json:"phases"`

	Flags       flags.Flags                   `json:"flags"`
	OutputTypes installable.CustomOutputTypes `json:"outputTypes,omitzero"`
	Fleet       *fleet.Fleet                  `json:"fleet"`

	Theme Theme `json:"-"`
}

type Snapshot struct {
	PanixVersion string    `json:"panixVersion"`
	StartTime    time.Time `json:"startTime"`

	Reason        SnapshotReason       `json:"reason"`
	SnapshotTime  time.Time            `json:"snapshotTime"`
	WorkflowError *jsonerror.JSONError `json:"workflowError,omitzero"`
}

type SnapshotReason string

const (
	SnapshotReasonManual SnapshotReason = "manual"
	SnapshotReasonRetry  SnapshotReason = "retry"
	SnapshotReasonExit   SnapshotReason = "exit"
)

func (sr SnapshotReason) String() string {
	return string(sr)
}

// PostUnmarshalSnapshotInit rehydrates a decoded snapshot. Theme resolution is
// best-effort and does not prevent replay.
func (c *Config) PostUnmarshalSnapshotInit(themesFile *string) {
	c.resolveSnapshotTheme(themesFile)

	if c.Fleet != nil {
		c.Fleet.PostUnmarshalInit()
		c.Fleet.RefreshMachineInfos()
	}
}

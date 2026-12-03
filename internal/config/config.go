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

// Config holds the resolved deployment and live workflow state. It is also
// the on-disk snapshot format.
type Config struct {
	Nix *nixver.Info `json:"nix,omitempty"`

	// Internal, exportable
	Snapshot Snapshot      `json:"snapshot"`
	Phases   []phase.Phase `json:"phases"`

	Flags       flags.Flags                   `json:"flags"`
	OutputTypes installable.CustomOutputTypes `json:"output_types,omitempty"`
	Fleet       *fleet.Fleet                  `json:"fleet"`

	Theme Theme `json:"-"`
}

type Snapshot struct {
	PanixVersion string    `json:"panix_version"`
	StartTime    time.Time `json:"start_time"`

	Reason        SnapshotReason       `json:"reason"`
	SnapshotTime  time.Time            `json:"snapshot_time"`
	WorkflowError *jsonerror.JSONError `json:"workflow_error,omitempty"`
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

package buildlogs

import (
	"os"
	"strconv"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	configtree "github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/tui/phaseflow"
	"github.com/mihakrumpestar/panix/internal/tui/statstable"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/mihakrumpestar/panix/pkg/tui/tree"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

var allPhases = phase.PhasesInOrder()

// View-only benchmarks: Render without Recalculate (measures pure rendering cost).
func Benchmark__View_1x3x1(b *testing.B)  { benchView(b, 1, 3, 1) }
func Benchmark__View_1x3x4(b *testing.B)  { benchView(b, 1, 3, 4) }
func Benchmark__View_2x16x4(b *testing.B) { benchView(b, 2, 16, 4) }

// Full-path benchmarks: Recalculate + Render (measures the production TUI frame cost).
func Benchmark__Full_1x3x1(b *testing.B)  { benchFull(b, 1, 3, 1) }
func Benchmark__Full_1x3x4(b *testing.B)  { benchFull(b, 1, 3, 4) }
func Benchmark__Full_2x16x4(b *testing.B) { benchFull(b, 2, 16, 4) }

func benchView(b *testing.B, flakesCount, configsCount, machinesN int) {
	b.Helper()

	conf := makeTestConfig(flakesCount, configsCount, machinesN)
	buildLogs, cachedTree := setupRender(conf)
	viewportsInst, spinnersInst := buildLogs.viewports, buildLogs.spinners

	b.ResetTimer()

	for b.Loop() {
		target := buffer.NewLinesBuf()
		buildLogs.RenderInto(target, cachedTree, viewportsInst, spinnersInst)
		target.Release()
	}
}

func benchFull(b *testing.B, flakesCount, configsCount, machinesN int) {
	b.Helper()

	conf := makeTestConfig(flakesCount, configsCount, machinesN)
	buildLogs, cachedTree := setupRender(conf)
	viewportsInst, spinnersInst := buildLogs.viewports, buildLogs.spinners

	b.ResetTimer()

	for b.Loop() {
		conf.Fleet.Recalculate(conf.Phases)

		target := buffer.NewLinesBuf()
		buildLogs.RenderInto(target, cachedTree, viewportsInst, spinnersInst)
		target.Release()
	}
}

func setupRender(conf *config.Config) (*BuildLogs, *tree.Node) {
	scheme := testTheme()
	buildLogs := buildLogsFixture(conf, scheme, 0)
	buildLogs.statsTable = statstable.New(conf.Fleet, scheme)
	buildLogs.phaseStatus = phaseflow.New(conf.Fleet, scheme, conf.Phases)
	cachedTree := tree.NewTree(scheme.Tree.Enumerator.Style, TreeStep, tree.DefaultGlyphs())

	return buildLogs, cachedTree
}

func initPhaseXpaths(xp xpath.Xpath) map[phase.Phase]xpath.Xpath {
	phaseXpaths := make(map[phase.Phase]xpath.Xpath, len(allPhases))

	for _, p := range allPhases {
		phaseXpaths[p] = xp.NewXpathWithAppend(p.String())
	}

	return phaseXpaths
}

//nolint:funlen // test fixture builder
func makeTestConfig(flakesCount, configsCount, machinesN int) *config.Config {
	const outputType = installable.FlakeOutputType("nixosConfigurations")

	flakes := make(configtree.Entries[*flake.Flake], 0, flakesCount)

	for flakeIdx := range flakesCount {
		flakeName := "flake" + strconv.Itoa(flakeIdx)
		flakeObj := &flake.Flake{}
		flakeObj.Name = stringbyte.StringByte(flakeName)
		flakeObj.Xpath = xpath.New(flakeName)
		flakeObj.PhaseXpaths = initPhaseXpaths(flakeObj.Xpath)
		flakeObj.Logs = logs.New()
		outputs := make(configtree.Entries[*installable.Installable], 0, configsCount)

		for confIdx := range configsCount {
			cfgName := "cfg" + strconv.Itoa(confIdx)
			out := &installable.Installable{}
			out.Name = installable.AttributeName(cfgName)
			out.Type = outputType
			out.Xpath = xpath.New(flakeName, cfgName)
			out.PhaseXpaths = initPhaseXpaths(out.Xpath)
			out.Logs = logs.New()
			out.Machines = make(configtree.Entries[*machine.Machine], 0, machinesN)

			for machIdx := range machinesN {
				machName := "m" + strconv.Itoa(machIdx)
				states := [...]testMachineState{machineRunning, machineFinished, machineWithOutput, machineFailed}
				mach := newTestMachine(allPhases, states[machIdx%len(states)])
				mach.Name = stringbyte.StringByte(machName)
				mach.Xpath = xpath.New(flakeName, cfgName, machName)
				mach.PhaseXpaths = initPhaseXpaths(mach.Xpath)
				out.Machines = append(out.Machines, configtree.Entry[*machine.Machine]{Key: machName, Value: mach})
			}

			outputs = append(outputs, configtree.Entry[*installable.Installable]{Key: cfgName, Value: out})
		}

		flakeObj.Installables = configtree.Entries[configtree.Entries[*installable.Installable]]{
			{Key: outputType.String(), Value: outputs},
		}
		flakes = append(flakes, configtree.Entry[*flake.Flake]{Key: flakeName, Value: flakeObj})
	}

	fleetInst := &fleet.Fleet{
		Flakes: flakes,
		Logs:   logs.New(),
	}

	return &config.Config{
		Fleet:  fleetInst,
		Phases: allPhases,
	}
}

type testMachineState uint8

const (
	machineRunning testMachineState = iota
	machineFinished
	machineWithOutput
	machineFailed
)

func newTestMachine(phases []phase.Phase, state testMachineState) *machine.Machine {
	mach := &machine.Machine{}
	mach.Logs = logs.New()
	mach.State = atomicpointer.New[machine.State]()
	mach.MetaInspect = atomicpointer.New[machine.MetaInspect]()

	for idx, phaseI := range phases {
		phaseLog := mach.Logs.PhaseLogs.GetOrCreate(phaseI)
		phaseLog.TimeAndState.StartTimer()

		if state == machineRunning {
			continue
		}

		var phaseErr error
		if state == machineFailed {
			phaseErr = os.ErrNotExist
		}

		if state != machineWithOutput {
			phaseLog.TimeAndState.EndTimerWithError(phaseErr)
		}

		cmd := phaseLog.NewCommand(xpath.New("test"), describe(phaseI), "in progress...", "failed", []string{"nix", string(phaseI)}, 0)
		cmd.TimeAndState.StartTimer()

		if state != machineWithOutput {
			cmd.TimeAndState.EndTimerWithError(phaseErr)
		}

		switch state {
		case machineFinished:
			cmd.Output.WriteString("done in 0.5s")
		case machineWithOutput:
			cmd.Output.WriteString("output line 1")
			cmd.Output.WriteString("output line 2")
			cmd.Output.WriteString("output line 3")
		case machineFailed:
			if idx == 0 {
				cmd.Output.WriteString("error: something went wrong")
			}
		}
	}

	return mach
}

func describe(phaseI phase.Phase) string {
	switch phaseI {
	case phase.Inspect:
		return "inspect: check SSH reachability"
	case phase.Build:
		return "nix build .#nixosConfigurations.machine.config.system.build.toplevel"
	case phase.Bootstrap:
		return "bootstrap: initial provisioning"
	case phase.Transfer:
		return "nix copy --to ssh-ng://machine"
	case phase.Secrets:
		return "transfer secrets"
	case phase.Activate:
		return "nixos-rebuild switch"
	case phase.Rollback:
		return "rollback to previous generation"
	default:
		return string(phaseI)
	}
}

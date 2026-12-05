// Package selection defines the shared single-selection behavior of table rows
// and phase cells. A negative index means nothing is selected.
package selection

import "github.com/mihakrumpestar/panix/pkg/tui/zeroterm"

// Navigate returns the next selection, leaving it unchanged if navigation is
// blocked or the key cannot move it.
func Navigate(selected, count int, key string, blocked bool) int {
	if blocked || count == 0 {
		return selected
	}

	switch key {
	case "left":
		if selected > 0 {
			return selected - 1
		}
	case "right":
		if selected >= 0 && selected < count-1 {
			return selected + 1
		}
	default:
		return selected
	}

	return max(0, selected)
}

// Click toggles the first matching zone. A click outside the choices leaves
// the selection unchanged.
func Click(selected int, zones []zeroterm.ZoneID, msg zeroterm.MouseClickMsg) int {
	if len(zones) == 0 {
		return selected
	}

	id, ok := msg.ZoneID()
	if !ok {
		return selected
	}

	for idx, zone := range zones {
		if zone.Equal(id) {
			if idx == selected {
				return -1
			}

			return idx
		}
	}

	return selected
}

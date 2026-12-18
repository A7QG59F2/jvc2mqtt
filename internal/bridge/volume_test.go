package bridge

import "testing"

// The same values as bridge/jvc2mqtt.py's percent_to_volume and volume_to_percent.
func TestVolumeScales(t *testing.T) {
	for _, c := range []struct {
		percent float64
		volume  int
	}{{0, 0}, {0.4, 0}, {0.5, 1}, {1, 1}, {2, 1}, {3, 2}, {50, 25}, {67, 34}, {99, 50}, {100, 50}, {150, 50}, {-5, 0}} {
		if v := PercentToVolume(c.percent); v != c.volume {
			t.Errorf("%v%% → %d, want %d", c.percent, v, c.volume)
		}
	}
	if VolumeToPercent(34) != 68 || VolumeToPercent(1) != 2 {
		t.Error("volume to percent")
	}
}

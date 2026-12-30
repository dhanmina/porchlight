package model

import (
	"os"
	"path/filepath"
	"testing"
)

// Before v1.21 a limit could be 1% or 1 °C. Porchlight must start with such a file.
func TestOldLimits(t *testing.T) {
	few, many, right := 1, 150, 42
	s := NormalSettings()
	s.Alerts.Disk, s.Alerts.Memory, s.Alerts.Heat, s.Alerts.HeatNVMe, s.Alerts.HeatHDD = 1, 9, 1, 150, 40
	s.Things = append(s.Things, Thing{ID: "a", Name: "a", Kind: KindScript, Own: Limits{After: &right, Disk: &few, Memory: &right, Heat: &few}, OwnDrives: map[string]Limits{
		"d1": {Heat: &many, Disk: &right}, "d2": {Heat: &few}, "d3": {Heat: &right},
	}})
	if s.Check() == nil {
		t.Fatal("nobody may save this")
	}
	files := Files{Dir: t.TempDir()}
	if err := files.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	got, _, known, err := files.Load()
	if err != nil || !known {
		t.Fatal("it does not start:", err)
	}
	if a := got.Alerts; a.Disk != 85 || a.Memory != 90 || a.Heat != 80 || a.HeatNVMe != 70 || a.HeatHDD != 40 {
		t.Errorf("%+v", a)
	}
	x, _ := got.Thing("a")
	if x.Own.Disk != nil || x.Own.Heat != nil || *x.Own.Memory != 42 || *x.Own.After != 42 {
		t.Errorf("%+v", x.Own)
	}
	if d := x.OwnDrives; len(d) != 2 || d["d1"].Heat != nil || *d["d1"].Disk != 42 || *d["d3"].Heat != 42 {
		t.Errorf("%+v", d)
	}
}

func TestLimits(t *testing.T) {
	for _, one := range []struct {
		look, want string
		set        func(*Settings)
	}{
		{"c", "", func(s *Settings) { s.Alerts.Disk, s.Alerts.Memory, s.Alerts.Heat, s.Alerts.HeatHDD = 10, 100, 100, 30 }},
		{"c", "Type a number from 10 to 100.", func(s *Settings) { s.Alerts.Disk = 9 }},
		{"c", "Type a number from 10 to 100.", func(s *Settings) { s.Alerts.Memory = 101 }},
		{"c", "Type a temperature from 30 to 100 °C.", func(s *Settings) { s.Alerts.HeatNVMe = 29 }},
		{"f", "Type a temperature from 86 to 212 °F.", func(s *Settings) { s.Alerts.HeatHDD = 101 }},
	} {
		s := NormalSettings()
		s.Look.Heat = one.look
		one.set(&s)
		got := ""
		if err := s.Check(); err != nil {
			got = err.Error()
		}
		if got != one.want {
			t.Errorf("%q, not %q", got, one.want)
		}
	}
}

// Temperatures on the Overview are off in a new home, and a home from before keeps its choice.
func TestHeatOnTheOverview(t *testing.T) {
	files := Files{Dir: t.TempDir()}
	if s, _, known, err := files.Load(); err != nil || known || s.Overview.Heat || !s.Overview.Lately {
		t.Fatal("a new home:", s.Overview, known, err)
	}
	for text, want := range map[string]bool{`{"overview":{"heat":true,"lately":true}}`: true, `{"overview":{"heat":false,"lately":true}}`: false, `{"often":20}`: true} {
		os.WriteFile(filepath.Join(files.Dir, "settings.json"), []byte(text), 0o600)
		if s, _, known, err := files.Load(); err != nil || !known || s.Overview.Heat != want {
			t.Error(text, s.Overview, known, err)
		}
	}
}

package apply

import (
	"strings"
	"testing"
)

func TestFrigateRecordMismatchesNameEveryField(t *testing.T) {
	enabled := false
	continuous := 0.0
	view := FrigateRecordView{Enabled: &enabled, ContinuousDays: &continuous}
	expect := FrigateRecord{Enabled: true, ContinuousDays: 14, MotionDays: 30}

	mismatches := view.Mismatches(expect)
	if len(mismatches) != 3 {
		t.Fatalf("mismatches = %v, want one per field", mismatches)
	}
	want := []string{
		"record.enabled: the running Frigate reports false, the generated configuration expects true",
		"record.continuous.days: the running Frigate reports 0, the generated configuration expects 14",
		"record.motion.days: the running Frigate reports no value, the generated configuration expects 30",
	}
	for index, value := range want {
		if mismatches[index] != value {
			t.Errorf("mismatch %d = %q, want %q", index, mismatches[index], value)
		}
	}
	if view.Matches(expect) {
		t.Fatal("a view with three differences matched")
	}
}

func TestFrigateRecordFromConfigRequiresTheCompleteBlock(t *testing.T) {
	valid := []byte("record:\n    enabled: true\n    continuous:\n        days: 14\n    motion:\n        days: 30\n")
	record, err := frigateRecordFromConfig(valid)
	if err != nil {
		t.Fatal(err)
	}
	if !record.Enabled || record.ContinuousDays != 14 || record.MotionDays != 30 {
		t.Fatalf("parsed record = %+v", record)
	}

	for name, document := range map[string]string{
		"no record block": "mqtt:\n    enabled: false\n",
		"no enabled":      "record:\n    continuous:\n        days: 14\n    motion:\n        days: 30\n",
		"no continuous":   "record:\n    enabled: true\n    motion:\n        days: 30\n",
		"no motion days":  "record:\n    enabled: true\n    continuous:\n        days: 14\n    motion: {}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := frigateRecordFromConfig([]byte(document))
			if err == nil {
				t.Fatal("an incomplete record block was accepted")
			}
			if !strings.Contains(err.Error(), "no complete record block") {
				t.Fatalf("error = %v, want the missing block named", err)
			}
		})
	}
}

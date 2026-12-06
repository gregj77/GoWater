package scheduler

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreSaveListGetDelete(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	if schedules, err := store.List(); err != nil || len(schedules) != 0 {
		t.Fatalf("List on a fresh dir = %v, %v; want an empty slice", schedules, err)
	}

	schedule := Schedule{
		ID:      "min-temp-on",
		Name:    "MIN_TEMPERATURE autumn",
		Trigger: Trigger{Type: TriggerCron, Expr: "0 0 15 10 *", Timezone: "Europe/Warsaw"},
		Action:  Action{Type: ActionSetRule, Rule: "MIN_TEMPERATURE", Enabled: true},
	}
	if err := store.Save(schedule); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "min-temp-on.json")); err != nil {
		t.Fatalf("schedule file missing: %v", err)
	}

	loaded, err := store.Get("min-temp-on")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if loaded.Name != schedule.Name || loaded.Trigger.Expr != schedule.Trigger.Expr {
		t.Errorf("loaded = %+v, want %+v", loaded, schedule)
	}

	schedules, err := store.List()
	if err != nil || len(schedules) != 1 {
		t.Fatalf("List = %v, %v; want exactly 1 schedule", schedules, err)
	}

	if err := store.Delete("min-temp-on"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get("min-temp-on"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
	if err := store.Delete("min-temp-on"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete twice = %v, want ErrNotFound", err)
	}
}

func TestStoreRejectsUnsafeIDs(t *testing.T) {
	store := NewStore(t.TempDir())
	for _, id := range []string{"", "..", "a/b", "a\\b", "UPPER", "with space"} {
		if err := store.Save(Schedule{ID: id}); !errors.Is(err, ErrInvalidID) {
			t.Errorf("Save(%q) = %v, want ErrInvalidID", id, err)
		}
	}
}

func TestStoreDerivesIDFromFileName(t *testing.T) {
	dir := t.TempDir()
	body := `{"id":"wrong","name":"Boost",` +
		`"trigger":{"type":"once","at":"2026-03-14T18:00:00+01:00"},` +
		`"action":{"type":"set_rule","rule":"HOT_WATER_BOOST","enabled":true}}`
	if err := os.WriteFile(filepath.Join(dir, "boost.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := NewStore(dir).Get("boost")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if loaded.ID != "boost" {
		t.Errorf("id = %q, want the file name %q", loaded.ID, "boost")
	}
}

func TestStoreToleratesLegacyEnabledField(t *testing.T) {
	dir := t.TempDir()
	// Schedules used to carry a top-level "enabled" flag. Files written by that
	// version must keep loading - the unknown field is simply ignored.
	body := `{"id":"legacy","name":"Legacy","enabled":true,` +
		`"trigger":{"type":"once","at":"2026-03-14T18:00:00+01:00"},` +
		`"action":{"type":"set_rule","rule":"HOT_WATER_BOOST","enabled":true}}`
	if err := os.WriteFile(filepath.Join(dir, "legacy.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := NewStore(dir).Get("legacy")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if loaded.Name != "Legacy" || loaded.Action.Rule != "HOT_WATER_BOOST" {
		t.Errorf("loaded = %+v", loaded)
	}
}

func TestStoreDoesNotPersistNextRun(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	next := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	schedule := Schedule{
		ID:      "a",
		Name:    "a",
		Trigger: Trigger{Type: TriggerCron, Expr: "0 18 * * *"},
		Action:  Action{Type: ActionSetRule, Rule: "MIN_TEMPERATURE"},
		NextRun: &next,
	}
	if err := store.Save(schedule); err != nil {
		t.Fatalf("Save: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "nextRun") {
		t.Errorf("persisted file must not contain nextRun:\n%s", data)
	}
}

func TestStoreListReportsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(dir).List(); err == nil {
		t.Fatal("List with a malformed file = nil error, want a decode error")
	}
}

func TestStoreIgnoresNonJSONFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tmp-123"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	schedules, err := NewStore(dir).List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(schedules) != 0 {
		t.Errorf("List = %v, want only *.json files", schedules)
	}
}

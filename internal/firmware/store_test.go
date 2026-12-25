package firmware

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func espImage(size int) []byte {
	data := make([]byte, size)
	if size > 0 {
		data[0] = magicByte
	}
	for index := 1; index < size; index++ {
		data[index] = byte(index)
	}
	return data
}

func TestStoreSaveListLatest(t *testing.T) {
	store := NewStore(t.TempDir())

	if _, ok, err := store.Latest(); err != nil || ok {
		t.Fatalf("empty store Latest = (%v, %v), want (false, nil)", ok, err)
	}

	if _, err := store.Save("1.0.0", "first", bytes.NewReader(espImage(64))); err != nil {
		t.Fatalf("Save 1.0.0: %v", err)
	}
	if _, err := store.Save("1.1.0", "", bytes.NewReader(espImage(128))); err != nil {
		t.Fatalf("Save 1.1.0: %v", err)
	}

	latest, ok, err := store.Latest()
	if err != nil || !ok {
		t.Fatalf("Latest = (%v, %v), want ok", ok, err)
	}
	if latest.Version != "1.1.0" || latest.Size != 128 {
		t.Errorf("latest = %+v, want 1.1.0/128", latest)
	}
	if latest.SHA256 == "" {
		t.Error("latest SHA256 is empty")
	}

	images, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(images) != 2 || images[0].Version != "1.0.0" || images[1].Version != "1.1.0" {
		t.Errorf("List = %+v, want [1.0.0, 1.1.0]", images)
	}
	if images[0].Notes != "first" {
		t.Errorf("notes = %q, want %q", images[0].Notes, "first")
	}
}

func TestStoreSaveOverwrite(t *testing.T) {
	store := NewStore(t.TempDir())
	if _, err := store.Save("1.0.0", "", bytes.NewReader(espImage(64))); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	if _, err := store.Save("1.0.0", "", bytes.NewReader(espImage(200))); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	image, path, err := store.Get("1.0.0")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if image.Size != 200 {
		t.Errorf("size = %d, want 200", image.Size)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != 200 {
		t.Errorf("payload on disk = %v, want 200 bytes", info)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(), "1.0.0.json")); err != nil {
		t.Errorf("metadata file missing: %v", err)
	}
}

func TestStoreSaveRejectsNonImage(t *testing.T) {
	store := NewStore(t.TempDir())
	if _, err := store.Save("1.0.0", "", bytes.NewReader([]byte("plain text"))); !errors.Is(err, ErrNotAnImage) {
		t.Fatalf("err = %v, want ErrNotAnImage", err)
	}
	if _, err := store.Save("1.0.0", "", bytes.NewReader(nil)); !errors.Is(err, ErrNotAnImage) {
		t.Fatalf("empty err = %v, want ErrNotAnImage", err)
	}
}

func TestStoreSaveRejectsInvalidVersion(t *testing.T) {
	store := NewStore(t.TempDir())
	for _, version := range []string{"", "../evil", "a/b", "with space", "-dash", ".dot"} {
		if _, err := store.Save(version, "", bytes.NewReader(espImage(16))); !errors.Is(err, ErrInvalidVersion) {
			t.Errorf("Save(%q) err = %v, want ErrInvalidVersion", version, err)
		}
	}
}

func TestStoreGetAndDelete(t *testing.T) {
	store := NewStore(t.TempDir())
	if _, _, err := store.Get("9.9.9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get err = %v, want ErrNotFound", err)
	}

	if _, err := store.Save("1.0.0", "", bytes.NewReader(espImage(32))); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Delete("1.0.0"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := store.Delete("1.0.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete err = %v, want ErrNotFound", err)
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.2.0", "1.10.0", -1},
		{"1.10.0", "1.2.0", 1},
		{"v2.0", "1.9.9", 1},
		{"1.1", "1.1.0", 0},
		{"1.0.0-rc1", "1.0.0", 0},
		{"1.0.0", "1.0.0+build", 0},
		{"", "1.0", -1},
	}
	for _, testCase := range cases {
		if got := Compare(testCase.a, testCase.b); got != testCase.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", testCase.a, testCase.b, got, testCase.want)
		}
	}
}

func TestStoreDeviceState(t *testing.T) {
	store := NewStore(t.TempDir())

	if _, ok, err := store.DeviceState(); err != nil || ok {
		t.Fatalf("empty DeviceState = (%v, %v), want (false, nil)", ok, err)
	}

	state := DeviceState{Version: "1.2.3", Status: "booted", ReportedAt: time.Now().UTC()}
	if err := store.SaveDeviceState(state); err != nil {
		t.Fatalf("SaveDeviceState: %v", err)
	}
	got, ok, err := store.DeviceState()
	if err != nil || !ok {
		t.Fatalf("DeviceState = (%v, %v), want ok", ok, err)
	}
	if got.Version != "1.2.3" || got.Status != "booted" {
		t.Errorf("state = %+v", got)
	}

	// The device-state file lives beside the images and must not be listed as one.
	if _, err := store.Save("1.0.0", "", bytes.NewReader(espImage(32))); err != nil {
		t.Fatalf("Save image: %v", err)
	}
	images, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(images) != 1 || images[0].Version != "1.0.0" {
		t.Errorf("List = %+v, want only 1.0.0 (device.json must be skipped)", images)
	}
}

func TestValidVersion(t *testing.T) {
	if !ValidVersion("1.2.3") || !ValidVersion("v1.0-rc1") {
		t.Error("valid versions were rejected")
	}
	if ValidVersion("") || ValidVersion("../x") || ValidVersion("a b") {
		t.Error("invalid versions were accepted")
	}
}

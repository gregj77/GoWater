// Package firmware stores the ESP32 firmware images GoWater hands out to the
// device: one .bin payload plus a .json metadata file per version, in a single
// directory (bind it to a persistent volume). The directory is read on every
// call, so an image dropped in by hand is picked up too.
package firmware

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotFound is returned when no image matches the requested version.
	ErrNotFound = errors.New("firmware image not found")
	// ErrInvalidVersion is returned for versions that are not safe file names.
	ErrInvalidVersion = errors.New("invalid firmware version")
	// ErrNotAnImage is returned when the payload does not look like an ESP32
	// application image (the first byte must be the 0xE9 magic).
	ErrNotAnImage = errors.New("payload is not an ESP32 application image")
)

// MaxImageBytes bounds an upload. A full image is ~0.9 MiB; the headroom keeps
// a larger build acceptable without letting an accident fill the volume.
const MaxImageBytes = 8 << 20

// magicByte is the ESP32 application image magic. A real firmware.bin starts
// with 0xE9; anything else is almost certainly not an app image.
const magicByte = 0xE9

// versionPattern keeps a version usable as a bare file name (no path
// separators, no traversal): a version, optionally tagged.
var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)

// deviceStateFile records the controller's last self-report. It lives beside the
// images but is not one of them; list() skips it by name.
const deviceStateFile = "device.json"

// Image is the metadata GoWater keeps next to a stored payload.
type Image struct {
	Version    string    `json:"version"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256"`
	Notes      string    `json:"notes,omitempty"`
	UploadedAt time.Time `json:"uploadedAt"`
}

// DeviceState is what the controller last reported about itself
// (POST /agent/v1/report): the version it runs and when it said so.
type DeviceState struct {
	Version    string    `json:"version"`
	Status     string    `json:"status,omitempty"`
	Message    string    `json:"message,omitempty"`
	ReportedAt time.Time `json:"reportedAt"`
}

// Store keeps the images inside a directory.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore points a store at a directory (which may not exist yet).
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// Dir returns the directory images are stored in.
func (s *Store) Dir() string {
	return s.dir
}

// ValidVersion reports whether a version can be used as a file name.
func ValidVersion(version string) bool {
	return versionPattern.MatchString(version)
}

// Compare orders two versions by their dot-separated numeric segments (a
// leading "v" and any pre-release/build suffix are ignored). It returns -1, 0
// or 1. Unparseable segments count as 0, so a non-numeric tag still compares
// deterministically instead of panicking.
func Compare(a, b string) int {
	as := numericSegments(a)
	bs := numericSegments(b)
	length := len(as)
	if len(bs) > length {
		length = len(bs)
	}
	for i := 0; i < length; i++ {
		var av, bv int
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		switch {
		case av < bv:
			return -1
		case av > bv:
			return 1
		}
	}
	return 0
}

func numericSegments(version string) []int {
	version = strings.TrimSpace(version)
	version = strings.TrimLeft(version, "vV")
	if index := strings.IndexAny(version, "-+"); index >= 0 {
		version = version[:index]
	}
	if version == "" {
		return nil
	}
	parts := strings.Split(version, ".")
	segments := make([]int, 0, len(parts))
	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil {
			value = 0
		}
		segments = append(segments, value)
	}
	return segments
}

// List returns every stored image, oldest version first. A missing directory is
// not an error: it simply means nothing is published yet.
func (s *Store) List() ([]Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

func (s *Store) list() ([]Image, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Image{}, nil
		}
		return nil, fmt.Errorf("read firmware directory: %w", err)
	}

	images := make([]Image, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == deviceStateFile || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		image, err := s.readMeta(strings.TrimSuffix(name, filepath.Ext(name)))
		if err != nil {
			return nil, err
		}
		images = append(images, image)
	}

	sort.Slice(images, func(i, j int) bool {
		if c := Compare(images[i].Version, images[j].Version); c != 0 {
			return c < 0
		}
		return images[i].Version < images[j].Version
	})
	return images, nil
}

// Get returns the metadata and the payload path of a single image.
func (s *Store) Get(version string) (Image, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	version = strings.TrimSpace(version)
	if err := validateVersion(version); err != nil {
		return Image{}, "", err
	}
	image, err := s.readMeta(version)
	if err != nil {
		return Image{}, "", err
	}
	path := s.binPath(version)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Image{}, "", fmt.Errorf("%w: %s", ErrNotFound, version)
		}
		return Image{}, "", fmt.Errorf("stat firmware payload %s: %w", version, err)
	}
	return image, path, nil
}

// Latest returns the newest stored image (by version). ok is false when nothing
// is published.
func (s *Store) Latest() (Image, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	images, err := s.list()
	if err != nil {
		return Image{}, false, err
	}
	if len(images) == 0 {
		return Image{}, false, nil
	}
	return images[len(images)-1], true, nil
}

func (s *Store) readMeta(version string) (Image, error) {
	data, err := os.ReadFile(s.metaPath(version))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Image{}, fmt.Errorf("%w: %s", ErrNotFound, version)
		}
		return Image{}, fmt.Errorf("read firmware metadata %s: %w", version, err)
	}

	var image Image
	if err := json.Unmarshal(data, &image); err != nil {
		return Image{}, fmt.Errorf("decode firmware metadata %s: %w", version, err)
	}
	// The file name is authoritative; a version in the body never overrides it.
	image.Version = version
	return image, nil
}

// Save stores a payload and its metadata atomically (temp file + rename), so a
// bind-mounted volume never observes a partial image. Re-uploading a version
// replaces it. The payload must start with the ESP32 image magic byte.
func (s *Store) Save(version, notes string, content io.Reader) (Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	version = strings.TrimSpace(version)
	if err := validateVersion(version); err != nil {
		return Image{}, err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Image{}, fmt.Errorf("create firmware directory: %w", err)
	}

	data, err := io.ReadAll(io.LimitReader(content, MaxImageBytes+1))
	if err != nil {
		return Image{}, fmt.Errorf("read firmware payload: %w", err)
	}
	if len(data) == 0 {
		return Image{}, fmt.Errorf("%w: empty payload", ErrNotAnImage)
	}
	if int64(len(data)) > MaxImageBytes {
		return Image{}, fmt.Errorf("firmware payload exceeds %d bytes", MaxImageBytes)
	}
	if data[0] != magicByte {
		return Image{}, fmt.Errorf("%w: first byte 0x%02X", ErrNotAnImage, data[0])
	}

	sum := sha256.Sum256(data)
	image := Image{
		Version:    version,
		Size:       int64(len(data)),
		SHA256:     hex.EncodeToString(sum[:]),
		Notes:      strings.TrimSpace(notes),
		UploadedAt: time.Now().UTC(),
	}

	if err := writeFileAtomic(s.binPath(version), data); err != nil {
		return Image{}, err
	}

	meta, err := json.MarshalIndent(image, "", "  ")
	if err != nil {
		return Image{}, fmt.Errorf("encode firmware metadata: %w", err)
	}
	meta = append(meta, '\n')
	if err := writeFileAtomic(s.metaPath(version), meta); err != nil {
		return Image{}, err
	}
	return image, nil
}

// Delete removes an image (payload and metadata).
func (s *Store) Delete(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	version = strings.TrimSpace(version)
	if err := validateVersion(version); err != nil {
		return err
	}

	metaErr := os.Remove(s.metaPath(version))
	binErr := os.Remove(s.binPath(version))
	if errors.Is(metaErr, os.ErrNotExist) && errors.Is(binErr, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrNotFound, version)
	}
	if metaErr != nil && !errors.Is(metaErr, os.ErrNotExist) {
		return fmt.Errorf("delete firmware metadata %s: %w", version, metaErr)
	}
	if binErr != nil && !errors.Is(binErr, os.ErrNotExist) {
		return fmt.Errorf("delete firmware payload %s: %w", version, binErr)
	}
	return nil
}

// SaveDeviceState records the controller's last self-report (atomic write), so
// "installed vs available" survives a GoWater restart.
func (s *Store) SaveDeviceState(state DeviceState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create firmware directory: %w", err)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode device state: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(s.deviceStatePath(), data)
}

// DeviceState returns the last self-report; ok is false when none was recorded.
func (s *Store) DeviceState() (DeviceState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.deviceStatePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DeviceState{}, false, nil
		}
		return DeviceState{}, false, fmt.Errorf("read device state: %w", err)
	}

	var state DeviceState
	if err := json.Unmarshal(data, &state); err != nil {
		return DeviceState{}, false, fmt.Errorf("decode device state: %w", err)
	}
	return state, true, nil
}

func (s *Store) deviceStatePath() string {
	return filepath.Join(s.dir, deviceStateFile)
}

func validateVersion(version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("%w: %q", ErrInvalidVersion, version)
	}
	return nil
}

func (s *Store) binPath(version string) string {
	return filepath.Join(s.dir, version+".bin")
}

func (s *Store) metaPath(version string) string {
	return filepath.Join(s.dir, version+".json")
}

func writeFileAtomic(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

package scheduler

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrNotFound is returned when no file matches the requested id.
	ErrNotFound = errors.New("schedule not found")
	// ErrInvalidID is returned for ids that are not safe file names.
	ErrInvalidID = errors.New("invalid schedule id")
)

// idPattern keeps an id usable as a bare file name (no path separators, no
// traversal, no surprising characters).
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidID reports whether an id can be used as a schedule file name.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// Store keeps one JSON file per schedule inside a directory. The directory is
// read on every call, so edits made outside GoWater are picked up immediately.
type Store struct {
	dir string
	mu  sync.Mutex
}

func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// Dir returns the directory schedules are stored in.
func (s *Store) Dir() string {
	return s.dir
}

// List returns every schedule sorted by id. A missing directory is not an error:
// it simply means no schedules are defined yet.
func (s *Store) List() ([]Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

func (s *Store) list() ([]Schedule, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Schedule{}, nil
		}
		return nil, fmt.Errorf("read schedules directory: %w", err)
	}

	schedules := make([]Schedule, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		schedule, err := s.read(strings.TrimSuffix(name, filepath.Ext(name)))
		if err != nil {
			return nil, err
		}
		schedules = append(schedules, schedule)
	}
	sort.Slice(schedules, func(i, j int) bool { return schedules[i].ID < schedules[j].ID })
	return schedules, nil
}

// Get returns a single schedule by id.
func (s *Store) Get(id string) (Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateID(id); err != nil {
		return Schedule{}, err
	}
	return s.read(id)
}

func (s *Store) read(id string) (Schedule, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Schedule{}, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return Schedule{}, fmt.Errorf("read schedule %s: %w", id, err)
	}

	var schedule Schedule
	if err := json.Unmarshal(data, &schedule); err != nil {
		return Schedule{}, fmt.Errorf("decode schedule %s: %w", id, err)
	}
	// The file name is authoritative; an id in the body never overrides it.
	schedule.ID = id
	return schedule, nil
}

// Save writes a schedule atomically (temp file + rename) so a bind-mounted
// volume never observes a partially written file.
func (s *Store) Save(schedule Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(schedule)
}

func (s *Store) save(schedule Schedule) error {
	if err := validateID(schedule.ID); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create schedules directory: %w", err)
	}

	data, err := json.MarshalIndent(schedule.disk(), "", "  ")
	if err != nil {
		return fmt.Errorf("encode schedule %s: %w", schedule.ID, err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp schedule file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temp schedule file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temp schedule file: %w", err)
	}
	if err := os.Rename(tempPath, s.path(schedule.ID)); err != nil {
		return fmt.Errorf("replace schedule %s: %w", schedule.ID, err)
	}
	return nil
}

// Delete removes a schedule file.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateID(id); err != nil {
		return err
	}
	if err := os.Remove(s.path(id)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return fmt.Errorf("delete schedule %s: %w", id, err)
	}
	return nil
}

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}

func validateID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrInvalidID, id)
	}
	return nil
}

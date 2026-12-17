package comments

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"loov.dev/lensm/internal/atomicfile"
)

const commentsFileVersion = 1

type View string

const (
	ViewSource    View = "source"
	ViewGoAsm     View = "go_asm"
	ViewNativeAsm View = "native_asm"
)

type Coord struct {
	// Entry hints which body to reopen. Source comments still follow a line across builds.
	Entry    uint64 `json:"entry,omitempty"`
	Binary   string `json:"binary,omitempty"`
	Function string `json:"function"`
	View     View   `json:"view"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	PC       uint64 `json:"pc,omitempty"`
	PCHex    string `json:"pc_hex,omitempty"`
}

type Record struct {
	Coord
	Text      string    `json:"text"`
	UpdatedAt time.Time `json:"updated_at"`
}

type commentsDiskFile struct {
	Version  int               `json:"version"`
	Binary   string            `json:"binary,omitempty"`
	Comments []json.RawMessage `json:"comments"`
}

type Store struct {
	mu      sync.RWMutex
	path    string
	binary  string
	records map[string]Record
	loadErr error
	// touched marks keys mutated since the last sync with the file;
	// saves merge the on-disk state for all other keys, so another lensm
	// process writing the same sidecar loses only conflicting edits to
	// the same record, not its whole set of comments.
	touched map[string]bool
	// preserved holds records this version doesn't understand (e.g. views
	// added by a newer lensm), kept verbatim so saving doesn't destroy them.
	preserved []json.RawMessage
}

func DefaultPath(binaryPath string) string {
	if binaryPath == "" {
		return ""
	}
	return CleanPath(binaryPath) + ".lensm-comments.json"
}

// Open loads the sidecar at path for binaryPath; an empty path means the
// default sidecar next to the binary.
//
// When the sidecar can't be loaded, Open returns the error together with
// an empty store that keeps the path. Saving to it fails for as long as
// the file stays unreadable, so the file isn't overwritten, and succeeds
// once the file is fixed.
func Open(path, binaryPath string) (*Store, error) {
	if path == "" {
		path = DefaultPath(binaryPath)
	}
	store := NewMemory(binaryPath)
	store.path = path
	if path == "" {
		return store, nil
	}
	store.loadErr = store.load()
	return store, store.loadErr
}

// Reopen refreshes the same sidecar in place so pending requests and
// the window keep sharing writes across a reload.
func (store *Store) Reopen(path, binaryPath string) (*Store, error) {
	if store == nil || store.path != path || path == "" || store.binary != CleanPath(binaryPath) {
		return Open(path, binaryPath)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.touched) != 0 {
		return store, store.mergeExternalLocked()
	}
	fresh, err := Open(path, binaryPath)
	store.loadErr = err
	if err == nil {
		store.records, store.preserved = fresh.records, fresh.preserved
	}
	return store, err
}

// NewMemory returns a store for binaryPath that never touches disk.
func NewMemory(binaryPath string) *Store {
	return &Store{
		binary:  CleanPath(binaryPath),
		records: map[string]Record{},
		touched: map[string]bool{},
	}
}

// LoadError reports the last attempt to read or merge the sidecar.
func (store *Store) LoadError() error {
	if store == nil {
		return nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	return store.loadErr
}

func (store *Store) Path() string {
	if store == nil {
		return ""
	}
	return store.path
}

func (store *Store) Binary() string { return store.binary }

func (store *Store) Get(coord Coord) string {
	if store == nil {
		return ""
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	rec, ok := store.records[store.key(coord)]
	if !ok {
		return ""
	}
	return rec.Text
}

func (store *Store) Set(coord Coord, text string) error {
	return store.set(coord, text, true, nil)
}

// SetBuffered updates the comment in memory and defers the disk write
// until Flush, so typing in an editor doesn't rewrite the sidecar on
// every keystroke.
func (store *Store) SetBuffered(coord Coord, text string) error {
	return store.set(coord, text, false, nil)
}

// ReplaceBuffered commits an editor draft only if another writer has
// not replaced the text since the editor read it.
func (store *Store) ReplaceBuffered(coord Coord, old, text string) error {
	return store.set(coord, text, false, &old)
}

func (store *Store) set(coord Coord, text string, persist bool, old *string) error {
	if store == nil {
		return errors.New("comment store is not initialized")
	}
	text = strings.TrimSpace(text)
	if err := coord.validate(); err != nil {
		return err
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if persist && store.path != "" {
		lock, err := store.lockAndMerge()
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	return store.setLocked(coord, text, persist, old)
}

// DeleteStored removes a comment whose position no longer exists in the
// listing. A supplied entry must still identify the stored source body.
func (store *Store) DeleteStored(coord Coord, entrySpecified bool) (bool, error) {
	if err := coord.validate(); err != nil {
		return false, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.path != "" {
		lock, err := store.lockAndMerge()
		if err != nil {
			return false, err
		}
		defer lock.Close()
	}
	rec, ok := store.records[store.key(coord)]
	if !ok || entrySpecified && rec.Entry != coord.Entry {
		return false, nil
	}
	err := store.setLocked(coord, "", true, nil)
	return err == nil, err
}

func (store *Store) setLocked(coord Coord, text string, persist bool, old *string) error {
	key := store.key(coord)
	existing, exists := store.records[key]
	if old != nil && *old != existing.Text {
		return errors.New("comment changed while editing")
	}
	if text == "" {
		// Even when the record isn't in memory it may exist on disk,
		// written by another process sharing the sidecar; fall through so
		// the deletion is recorded and the next save drops it instead of
		// re-adopting it.
		delete(store.records, key)
	} else {
		coord = store.Normalize(coord)
		if exists && existing.Text == text && existing.Entry == coord.Entry {
			if persist && len(store.touched) != 0 {
				return store.saveLocked()
			}
			return nil
		}
		store.records[key] = Record{
			Coord:     coord,
			Text:      text,
			UpdatedAt: time.Now().UTC(),
		}
	}
	wasTouched := store.touched[key]
	store.touched[key] = true
	if !persist {
		return nil
	}
	if err := store.saveLocked(); err != nil {
		// Roll back so the in-memory store keeps matching the file.
		if exists {
			store.records[key] = existing
		} else {
			delete(store.records, key)
		}
		if !wasTouched {
			delete(store.touched, key)
		}
		return err
	}
	return nil
}

// Flush writes buffered changes to disk.
func (store *Store) Flush() error {
	if store == nil {
		return nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.touched) == 0 {
		return nil
	}
	if store.path != "" {
		lock, err := store.lockAndMerge()
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	return store.saveLocked()
}

// ClearBuffered clears the list only if it still matches what the
// user saw when they asked to clear it.
func (store *Store) ClearBuffered(shown []Record) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if !slices.Equal(store.allLocked(), shown) {
		return errors.New("comments changed before clearing")
	}
	for key := range store.records {
		store.touched[key] = true
	}
	clear(store.records)
	return nil
}

func (store *Store) All() []Record {
	if store == nil {
		return nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	return store.allLocked()
}

func (store *Store) allLocked() []Record {
	out := make([]Record, 0, len(store.records))
	for _, rec := range store.records {
		out = append(out, rec)
	}
	sortCommentRecords(out)
	return out
}

func (store *Store) Filter(function string, view View) []Record {
	if store == nil {
		return nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	var out []Record
	for _, rec := range store.records {
		if function != "" && rec.Function != function {
			continue
		}
		if view != "" && rec.View != view {
			continue
		}
		out = append(out, rec)
	}
	sortCommentRecords(out)
	return out
}

func (store *Store) ForSource(function, file string, line int) string {
	return store.Get(Coord{
		Function: function,
		View:     ViewSource,
		File:     file,
		Line:     line,
	})
}

func (store *Store) ForAsm(function string, view View, pc uint64) string {
	return store.Get(Coord{
		Function: function,
		View:     view,
		PC:       pc,
	})
}

func (store *Store) SetSource(function, file string, line int, text string) error {
	return store.Set(Coord{
		Function: function,
		View:     ViewSource,
		File:     file,
		Line:     line,
	}, text)
}

func (store *Store) SetAsm(function string, view View, pc uint64, text string) error {
	return store.Set(Coord{
		Function: function,
		View:     view,
		PC:       pc,
	}, text)
}

func (store *Store) load() error {
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var disk commentsDiskFile
	if err := json.Unmarshal(data, &disk); err != nil {
		return fmt.Errorf("load comments from %q: %w", store.path, err)
	}
	if disk.Version != 0 && disk.Version != commentsFileVersion {
		return fmt.Errorf("unsupported comments file version %d in %q", disk.Version, store.path)
	}
	store.preserved = nil
	for key, rec := range store.decodeRecords(disk) {
		store.records[key] = rec
	}
	return nil
}

// decodeRecords yields the valid, non-empty records of a comments file
// keyed for the store; entries it can't decode or validate are kept
// verbatim in store.preserved so a save doesn't destroy them.
func (store *Store) decodeRecords(disk commentsDiskFile) iter.Seq2[string, Record] {
	return func(yield func(string, Record) bool) {
		for _, raw := range disk.Comments {
			var rec Record
			if err := json.Unmarshal(raw, &rec); err != nil {
				store.preserved = append(store.preserved, raw)
				continue
			}
			if rec.Binary == "" {
				rec.Binary = cmp.Or(disk.Binary, store.binary)
			}
			rec.PCHex = commentPCHex(rec.Coord)
			if err := rec.Coord.validate(); err != nil {
				store.preserved = append(store.preserved, raw)
				continue
			}
			if rec.Text == "" {
				continue
			}
			if !yield(store.key(rec.Coord), rec) {
				return
			}
		}
	}
}

func (store *Store) lockAndMerge() (*os.File, error) {
	lock, err := atomicfile.Lock(store.path)
	if err != nil {
		return nil, err
	}
	if err := store.mergeExternalLocked(); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func (store *Store) saveLocked() error {
	if store.path == "" {
		clear(store.touched)
		return nil
	}
	records := store.allLocked()

	// Don't create a file just to record that nothing exists, e.g. after
	// deleting a comment that was never saved.
	if len(records) == 0 && len(store.preserved) == 0 {
		if _, err := os.Stat(store.path); errors.Is(err, os.ErrNotExist) {
			clear(store.touched)
			return nil
		}
	}

	comments := make([]json.RawMessage, 0, len(records)+len(store.preserved))
	for _, rec := range records {
		raw, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		comments = append(comments, raw)
	}
	comments = append(comments, store.preserved...)

	data, err := json.MarshalIndent(commentsDiskFile{
		Version:  commentsFileVersion,
		Binary:   store.binary,
		Comments: comments,
	}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if err := atomicfile.Write(store.path, data, 0o644); err != nil {
		return err
	}
	// The in-memory state now matches the file again.
	clear(store.touched)
	return nil
}

// mergeExternalLocked folds records another lensm process wrote to the
// sidecar into the in-memory store before a full-file rewrite. Keys
// mutated locally since the last sync win; everything else — additions,
// edits, and deletions from the other process — is adopted, so two
// processes sharing a sidecar lose at most conflicting edits to the
// same record instead of each other's whole comment sets.
//
// A file it can't parse, or one from a newer lensm, is an error: the
// save would replace it with only this process's records.
func (store *Store) mergeExternalLocked() error {
	disk, err := Open(store.path, store.binary)
	store.loadErr = err
	if err != nil {
		return fmt.Errorf("not overwriting %q: %w", store.path, err)
	}
	for key := range store.touched {
		if rec, ok := store.records[key]; ok {
			disk.records[key] = rec
		} else {
			delete(disk.records, key)
		}
	}
	store.records, store.preserved = disk.records, disk.preserved
	return nil
}

func (store *Store) Normalize(coord Coord) Coord {
	coord.Binary = cmp.Or(coord.Binary, store.binary)
	coord.Binary = CleanPath(coord.Binary)
	coord.PCHex = commentPCHex(coord)
	return coord
}

// key identifies a record within the store. It skips Normalize: the
// binary and pc_hex aren't part of it, and cleaning the binary path ran
// filepath.Abs for every row the code view draws.
func (store *Store) key(coord Coord) string {
	switch coord.View {
	case ViewSource:
		return fmt.Sprintf("%s\x00%s\x00%s\x00%d", coord.Function, coord.View, CleanPath(coord.File), coord.Line)
	case ViewGoAsm, ViewNativeAsm:
		return fmt.Sprintf("%s\x00%s\x00%x", coord.Function, coord.View, coord.PC)
	default:
		return fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%x", coord.Function, coord.View, CleanPath(coord.File), coord.Line, coord.PC)
	}
}

func (coord Coord) validate() error {
	if coord.Function == "" {
		return errors.New("function is required")
	}
	switch coord.View {
	case ViewSource:
		if coord.File == "" {
			return errors.New("file is required for source comments")
		}
		if coord.Line <= 0 {
			return errors.New("line must be positive for source comments")
		}
	case ViewGoAsm, ViewNativeAsm:
	default:
		return fmt.Errorf("unsupported comment view %q", coord.View)
	}
	return nil
}

func sortCommentRecords(records []Record) {
	slices.SortFunc(records, func(a, b Record) int {
		if c := cmp.Compare(a.Function, b.Function); c != 0 {
			return c
		}
		if c := cmp.Compare(a.View, b.View); c != 0 {
			return c
		}
		if c := cmp.Compare(a.File, b.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		return cmp.Compare(a.PC, b.PC)
	})
}

func CleanPath(path string) string {
	if path == "" {
		return ""
	}
	// Abs cleans ".." lexically. Resolve its parents before that can
	// move the session and comments to a different file through a symlink.
	if strings.Contains(path, "..") {
		prefix := filepath.ToSlash(path)
		for {
			i, name := filepath.Split(prefix)
			if name == ".." {
				if real, err := filepath.EvalSymlinks(prefix); err == nil {
					path = filepath.Join(real, path[len(prefix):])
				}
				break
			}
			if i == "" || i == prefix {
				break
			}
			prefix = strings.TrimSuffix(i, "/")
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func FormatPC(pc uint64) string {
	return fmt.Sprintf("0x%x", pc)
}

func commentPCHex(coord Coord) string {
	if coord.View == ViewGoAsm || coord.View == ViewNativeAsm || coord.PC != 0 {
		return FormatPC(coord.PC)
	}
	return ""
}

package app

import (
	"context"
	"maps"
	"os"
	"sync/atomic"
	"time"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/fileinfo"
	"loov.dev/lensm/internal/gobuild"
	"loov.dev/lensm/internal/goobj"
)

type fileLoadRequest struct {
	generation uint64
	path       string
	resume     map[string]os.FileInfo // watch the displayed build without reopening it
}

type fileLoadResult struct {
	generation uint64
	file       disasm.File
	inputs     map[string]os.FileInfo
	err        error
}

// loader loads disassembly files on its own goroutine and, while watch
// is on, polls the current path for modifications with a debounce so
// a binary is not reloaded mid-write.
type loader struct {
	loadFile func(context.Context, string) (disasm.File, error)
	watch    atomic.Bool
	requests chan fileLoadRequest
	results  chan fileLoadResult
	cancel   context.CancelFunc
}

func newLoader(loadFile func(context.Context, string) (disasm.File, error), watch bool) *loader {
	ctx, cancel := context.WithCancel(context.Background())
	l := &loader{
		loadFile: loadFile,
		requests: make(chan fileLoadRequest, 1),
		results:  make(chan fileLoadResult, 1),
		cancel:   cancel,
	}
	l.watch.Store(watch)
	go l.run(ctx)
	return l
}

func (l *loader) Results() <-chan fileLoadResult { return l.results }

// SetWatch turns watching on or off. Turning it on reloads a binary
// that changed while it was off, since the last load's timestamps stay.
func (l *loader) SetWatch(on bool) { l.watch.Store(on) }

// Wait for an in-flight load and release any result the window never took.
func (l *loader) Close() {
	l.cancel()
	for result := range l.results {
		if result.file != nil {
			_ = result.file.Close()
		}
	}
}

// Request replaces any queued request; only the latest path matters.
// Main event loop only.
func (l *loader) Request(req fileLoadRequest) {
	select {
	case <-l.requests:
	default:
	}
	l.requests <- req
}

// finish publishes a result, replacing an unconsumed previous one and
// closing its file.
func (l *loader) finish(result fileLoadResult) {
	select {
	case old := <-l.results:
		if old.file != nil {
			_ = old.file.Close()
		}
	default:
	}
	l.results <- result
}

func (l *loader) run(ctx context.Context) {
	defer close(l.results)
	var last, pending map[string]os.FileInfo
	var pendingSince time.Time
	var path string
	var generation uint64
	var lastError string
	var watch gobuild.Watch
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()

	load := func(force bool, now time.Time) {
		if path == "" {
			return
		}

		// A source or module edit can change the dependency graph.
		settled := pending != nil && now.Sub(pendingSince) >= 300*time.Millisecond
		if settled {
			watch = gobuild.Watch{}
		}
		inputs, err := watchInputs(ctx, path, &watch)
		if err != nil {
			// Renaming the original file back preserves its timestamp.
			last, pending = nil, nil
			if msg := err.Error(); msg != lastError {
				lastError = msg
				l.finish(fileLoadResult{generation: generation, err: err})
			}
			return
		}
		lastError = ""
		if !force && maps.EqualFunc(inputs, last, fileinfo.Same) {
			pending = nil
			return
		}
		if !force {
			if !maps.EqualFunc(inputs, pending, fileinfo.Same) {
				pending = inputs
				pendingSince = now
				return
			}
			if !settled {
				return
			}
		}
		last = inputs
		pending = nil

		file, err := l.loadFile(ctx, path)
		l.finish(fileLoadResult{generation: generation, file: file, err: err, inputs: inputs})
	}

	for {
		select {
		case req := <-l.requests:
			lastError = ""
			path = req.path
			watch = gobuild.Watch{}
			generation = req.generation
			last, pending = req.resume, nil
			if last == nil {
				load(true, time.Now())
			}
		case now := <-tick.C:
			if l.watch.Load() {
				load(false, now)
			}
		case <-ctx.Done():
			return
		}
	}
}

// watchInputs tracks the binary or the files of a package's module.
func watchInputs(ctx context.Context, path string, watch *gobuild.Watch) (map[string]os.FileInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if stat.IsDir() && gobuild.IsPackage(path) {
		return watch.Inputs(ctx, path)
	}
	// The same binary can be resumed under its absolute path.
	return map[string]os.FileInfo{"": stat}, nil
}

// loadFile opens path, building it first when it is a package
// directory, returning a nil interface on failure rather than
// a nil *goobj.File that would compare non-nil.
func loadFile(ctx context.Context, path string) (disasm.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() && gobuild.IsPackage(path) {
		return loadPackage(ctx, path)
	}
	file, err := goobj.Load(path)
	if err != nil {
		return nil, err
	}
	return diskFile{file, info}, nil
}

// diskFile remembers which executable to copy when pinning a baseline.
// The path may already point at the next build when the UI gets it.
type diskFile struct {
	*goobj.File
	info os.FileInfo
}

func loadPackage(ctx context.Context, dir string) (disasm.File, error) {
	build, err := gobuild.Run(ctx, dir)
	if err != nil {
		return nil, err
	}
	file, err := goobj.Load(build.Binary)
	if err != nil {
		_ = build.Close()
		return nil, err
	}
	file.SetNotes(build.Notes)
	return builtFile{file, build}, nil
}

// builtFile is a binary lensm built, with the compiler diagnostics from
// the same build. Close removes the binary.
type builtFile struct {
	*goobj.File
	build *gobuild.Build
}

func (f builtFile) Close() error {
	err := f.File.Close()
	_ = f.build.Close()
	return err
}

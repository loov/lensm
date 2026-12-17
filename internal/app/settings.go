package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/atomicfile"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/syntax"
)

// dialogSettings contains exactly the preferences that Cancel restores.
type dialogSettings struct {
	Cost        string `json:"cost,omitempty"`
	CPU         string `json:"cpu"`
	ARM64CPU    string `json:"arm64_cpu"`
	SyntaxStyle string `json:"syntax_style"`
	Dark        bool   `json:"dark,omitempty"`
	ShowAsmHelp bool   `json:"show_asm_help"`
	// HoverLinksOnly draws only the hovered line's source-to-assembly
	// link instead of all of them.
	HoverLinksOnly bool `json:"hover_links_only,omitempty"`
	// SyncScroll scrolls the assembly and the source together.
	SyncScroll bool `json:"sync_scroll,omitempty"`
	TextSize   int  `json:"text_size,omitempty"`
	// FlameRight puts the flame graph right of the code instead of
	// below, and CallGraphBelow the call graph below instead of right.
	FlameRight     bool `json:"flame_right,omitempty"`
	CallGraphBelow bool `json:"call_graph_below,omitempty"`
	// FlameUp draws the flame graph's root at the bottom.
	FlameUp bool `json:"flame_up,omitempty"`
}

type AppSettings struct {
	dialogSettings
	ShowGoAsm     bool `json:"show_go_asm"`
	ShowNativeAsm bool `json:"show_native_asm"`
	ShowSource    bool `json:"show_source"`
	HideTimeline  bool `json:"hide_timeline,omitempty"`
	// HiddenMarks are the run time cost marks turned off in the
	// Diagnostics panel.
	HiddenMarks disasm.Mark `json:"hidden_marks,omitempty"`
	// HiddenNotes are the compiler note kinds turned off there. Not
	// omitted when empty, since the default hides some.
	HiddenNotes disasm.NoteKind `json:"hidden_notes"`
	// HideDiagnostics turns off every mark and note at once, keeping
	// the kinds chosen above for when they come back.
	HideDiagnostics bool    `json:"hide_diagnostics,omitempty"`
	SidebarRatio    float32 `json:"sidebar_ratio,omitempty"`
	// HideSidebar collapses the panel left of the code to its icon strip.
	HideSidebar bool `json:"hide_sidebar,omitempty"`
	// GraphRatio is the code's share of the width beside the profile graph.
	GraphRatio float32 `json:"graph_ratio,omitempty"`
	// BelowRatio is the share of the height above a graph below the code.
	BelowRatio float32 `json:"below_ratio,omitempty"`
	LastPath   string  `json:"last_path,omitempty"`
	// Sessions are the tabs left open in each binary, most recent first.
	Sessions []Session `json:"sessions,omitempty"`

	// OpenTabs and ActiveTab are the single session of older versions,
	// read once into Sessions.
	OpenTabs  []string `json:"open_tabs,omitempty"`
	ActiveTab string   `json:"active_tab,omitempty"`
}

// maxSessions is how many binaries keep their tabs.
const maxSessions = 20

// Session is the tabs open in one binary.
type Session struct {
	Path   string       `json:"path"`
	Tabs   []TabSession `json:"tabs,omitempty"`
	Active string       `json:"active,omitempty"`
	// Profile is the pprof profile shown with the binary, and
	// ProfileSample the value of it shown.
	Profile       string `json:"profile,omitempty"`
	ProfileSample string `json:"profile_sample,omitempty"`
	// BaseProfile is the profile Profile is compared with.
	BaseProfile string `json:"base_profile,omitempty"`
}

// TabSession is one open tab and the row selected in it, shown again
// when the tab reopens.
type TabSession struct {
	Func  string        `json:"func"`
	Entry uint64        `json:"entry,omitempty"`
	View  comments.View `json:"view,omitempty"`
	File  string        `json:"file,omitempty"`
	Line  int           `json:"line,omitempty"`
	PC    uint64        `json:"pc,omitempty"`
}

// session returns the session kept for path.
func (settings AppSettings) session(path string) (Session, bool) {
	for _, s := range settings.Sessions {
		if s.Path == path {
			return s, true
		}
	}
	return Session{}, false
}

// withSession puts s first, replacing the one for its path.
func (settings AppSettings) withSession(s Session) AppSettings {
	sessions := []Session{s}
	for _, old := range settings.Sessions {
		if old.Path != s.Path && len(sessions) < maxSessions {
			sessions = append(sessions, old)
		}
	}
	settings.Sessions = sessions
	return settings
}

func DefaultAppSettings() AppSettings {
	return AppSettings{
		dialogSettings: dialogSettings{
			CPU:         asmref.DefaultCPU,
			ARM64CPU:    cpucost.Firestorm,
			SyntaxStyle: syntax.StyleXcode,
			ShowAsmHelp: true,
			TextSize:    12,
		},
		ShowGoAsm:     true,
		ShowNativeAsm: true,
		ShowSource:    true,
		SidebarRatio:  0.15,
		GraphRatio:    0.55,
		BelowRatio:    0.6,
		// Most parameters leak somewhere and most pointer uses have a
		// nil check, so these would bury the other notes. The bounds
		// check mark already shows the remaining bounds checks.
		HiddenNotes: disasm.NoteLeak | disasm.NoteNil | disasm.NoteBounds,
	}
}

// LoadAppSettings reads the settings at path, or returns the defaults
// when there is no file yet.
func LoadAppSettings(path string) (AppSettings, error) {
	return readAppSettings(path, false)
}

func readAppSettings(path string, backup bool) (AppSettings, error) {
	settings := DefaultAppSettings()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settings, nil
		}
		return settings, err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		if !backup {
			return DefaultAppSettings(), fmt.Errorf("decode %s: %w", path, err)
		}
		// Back up the exact file about to be replaced under the write
		// lock. Link fails if a previous backup already exists.
		if linkErr := os.Link(path, path+".corrupt"); linkErr != nil {
			return DefaultAppSettings(), fmt.Errorf("decode %s: %v, backup failed: %w", path, err, linkErr)
		}
		return DefaultAppSettings(), nil
	}
	return settings.normalized(), nil
}

func (settings AppSettings) cpuFor(code *codeview.UI) string {
	if code != nil && code.Code != nil && code.Arch == "arm64" {
		return settings.ARM64CPU
	}
	return settings.CPU
}

// normalized fills invalid or missing values with defaults and drops
// references to tabs that don't exist; applied on both load and save so
// the file and the in-memory settings never disagree.
func (settings AppSettings) normalized() AppSettings {
	defaults := DefaultAppSettings()
	if codeview.CostIndex(settings.Cost) < 0 {
		settings.Cost = defaults.Cost
	}
	if settings.CPU != defaults.CPU && !slices.Contains(asmref.CPUs(), settings.CPU) {
		settings.CPU = defaults.CPU
	}
	if !slices.Contains(armCPUIDs, settings.ARM64CPU) {
		settings.ARM64CPU = defaults.ARM64CPU
	}
	settings.SyntaxStyle = syntax.NormalizeStyle(settings.SyntaxStyle)
	if settings.TextSize <= 0 {
		settings.TextSize = defaults.TextSize
	}
	if settings.GraphRatio <= 0 || settings.GraphRatio >= 1 {
		settings.GraphRatio = defaults.GraphRatio
	}
	if settings.BelowRatio <= 0 || settings.BelowRatio >= 1 {
		settings.BelowRatio = defaults.BelowRatio
	}
	if settings.SidebarRatio <= 0 || settings.SidebarRatio >= 1 {
		settings.SidebarRatio = defaults.SidebarRatio
	}
	settings.LastPath = comments.CleanPath(settings.LastPath)
	if len(settings.OpenTabs) > 0 && settings.LastPath != "" {
		if _, ok := settings.session(settings.LastPath); !ok {
			s := Session{Path: settings.LastPath, Active: settings.ActiveTab}
			for _, name := range settings.OpenTabs {
				s.Tabs = append(s.Tabs, TabSession{Func: name})
			}
			settings = settings.withSession(s)
		}
	}
	settings.OpenTabs, settings.ActiveTab = nil, ""
	sessions := settings.Sessions[:0:0]
	for _, s := range settings.Sessions {
		s.Path = comments.CleanPath(s.Path)
		seen := map[string]bool{}
		tabs := s.Tabs[:0:0]
		for _, tab := range s.Tabs {
			if tab.Func != "" && !seen[tab.Func] {
				seen[tab.Func] = true
				tabs = append(tabs, tab)
			}
		}
		s.Tabs = tabs
		if !seen[s.Active] {
			s.Active = ""
		}
		if s.Path != "" && len(sessions) < maxSessions {
			sessions = append(sessions, s)
		}
	}
	settings.Sessions = sessions
	return settings
}

// SaveAppSettings applies this window's changes since the last successful
// save to the latest file, keeping other windows' preferences and sessions.
func SaveAppSettings(path string, previous, settings AppSettings) error {
	settings = settings.normalized()
	lock, err := atomicfile.Lock(path)
	if err != nil {
		return err
	}
	defer lock.Close()
	disk, err := readAppSettings(path, true)
	if err != nil {
		return err
	}

	// Merge scalar preferences individually, including changes to zero
	// that omitempty would hide in a JSON diff.
	old, now, dst := reflect.ValueOf(previous), reflect.ValueOf(settings), reflect.ValueOf(&disk).Elem()
	for _, field := range reflect.VisibleFields(now.Type()) {
		if !field.IsExported() || field.Type.Kind() == reflect.Slice {
			continue
		}
		value := now.FieldByIndex(field.Index)
		if !value.Equal(old.FieldByIndex(field.Index)) {
			dst.FieldByIndex(field.Index).Set(value)
		}
	}
	// withSession prepends, so apply the newest session last.
	for _, session := range slices.Backward(settings.Sessions) {
		before, ok := previous.session(session.Path)
		if ok && reflect.DeepEqual(before, session) {
			if session.Path != settings.LastPath || previous.LastPath == settings.LastPath {
				continue
			}
			// A visit without edits only changes the order.
			if session, ok = disk.session(session.Path); !ok {
				continue
			}
		}
		disk = disk.withSession(session)
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(path, data, 0o644)
}

// AppSettingsPath is where settings live for the current user.
func AppSettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "lensm", "config.json"), nil
}

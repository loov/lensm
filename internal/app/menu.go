package app

import (
	"strings"
	"sync"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/gui"
)

// Menu bar items beyond the ones the window's app menu has.
const (
	menuGoAsm = 100 + iota
	menuNativeAsm
	menuSource
	menuDiagnostics
	menuSyncScroll
	menuGoTo
	menuFilter
	menuSidebar
	menuSort
	menuCloseTab
	menuFindNext
)

// Reserve a range of menu tags for each submenu, in settings order.
const (
	menuCostBase   = 200
	menuCPUBase    = 300
	menuARMCPUBase = 400
)

// Defer loading the instruction reference until a window needs it.
var cpuIDs = sync.OnceValue(asmref.CPUs)

var armCPUIDs = cpucost.ARM64CPUs()

func nativeCPUItems(base int, ids []string) []nativeMenuItem {
	items := make([]nativeMenuItem, len(ids))
	for i, id := range ids {
		items[i] = nativeMenuItem{Label: cpuLabel(id), Tag: base + i}
	}
	return items
}

func nativeCostItems() []nativeMenuItem {
	items := make([]nativeMenuItem, len(codeview.Costs))
	for i, cost := range codeview.Costs {
		items[i] = nativeMenuItem{Label: cost.Label, Tag: menuCostBase + i}
	}
	return items
}

// nativeMenuDef is one menu of the menu bar.
type nativeMenuDef struct {
	Title string
	Items []nativeMenuItem
}

// nativeMenuItem is a menu bar item, a separator without a label. Key
// is its shortcut with Command, and Option when Alt is set. Selector
// sends a standard action instead of reporting Tag.
type nativeMenuItem struct {
	Label    string
	Key      string
	Alt      bool
	Tag      int
	Selector string
	Submenu  func() []nativeMenuItem
}

// Tags cross the native menu boundary. The same binding drives key
// filters, the shortcut sheet and both menus.
type command struct{ label, key string }

var commands = [...]command{
	menuOpen:             {"Open…", "O"},
	menuReload:           {"Reload", "R"},
	menuWatch:            {"Watch for Changes", ""},
	menuOpenProfile:      {"Open Profile…", ""},
	menuCloseProfile:     {"Close Profile", ""},
	menuBaseProfile:      {"Compare Profile With…", ""},
	menuCloseBaseProfile: {"Stop Comparing Profiles", ""},
	menuPinBaseline:      {"Pin as Baseline", ""},
	menuCompare:          {"Compare With…", ""},
	menuStopCompare:      {"Stop Comparing", ""},
	menuProfileGraph:     {"Profile Graph", ""},
	menuInstructionCost:  {"Instruction Cost", ""},
	menuX86CPU:           {"x86 CPU", ""},
	menuARM64CPU:         {"ARM64 CPU", ""},
	menuDependencies:     {"Dependencies", ""},
	menuTimeline:         {"Dependency Timeline", ""},
	menuCopy:             {"Copy Selection", ""},
	menuBack:             {"Back", "["},
	menuForward:          {"Forward", "]"},
	menuSettings:         {"Settings…", ","},
	menuExamples:         {"Assembly Examples", ""},
	menuShortcuts:        {"Keyboard Shortcuts", ""},
	menuQuit:             {"Quit", "Q"},
	menuSidebar:          {"Sidebar", "B"},
	menuGoAsm:            {"Go Assembly", ""},
	menuNativeAsm:        {"Native Assembly", ""},
	menuSource:           {"Source", ""},
	menuDiagnostics:      {"Diagnostics", ""},
	menuSyncScroll:       {"Sync Scroll", ""},
	menuGoTo:             {"Go to Function…", "P"},
	menuFilter:           {"Filter Functions", "F"},
	menuFindNext:         {"Next match", "G"},
	menuCloseTab:         {"Close tab", "W"},
	menuSort:             {"Sort by", "S"},
}

func commandShortcut(tag int) string { return shortcut(commands[tag].key) }

func nativeCommand(tag int) nativeMenuItem {
	c := commands[tag]
	return nativeMenuItem{Label: c.label, Key: strings.ToLower(c.key), Tag: tag}
}

// menuBar lists the menu bar. Copy has no shortcut: the menu would
// take Command-C from the text fields too.
var menuBar = []nativeMenuDef{
	{"lensm", []nativeMenuItem{
		nativeCommand(menuSettings),
		{},
		{Label: "Hide lensm", Key: "h", Selector: "hide:"},
		{Label: "Hide Others", Key: "h", Alt: true, Selector: "hideOtherApplications:"},
		{Label: "Show All", Selector: "unhideAllApplications:"},
		{},
		{Label: "Quit lensm", Key: strings.ToLower(commands[menuQuit].key), Tag: menuQuit},
	}},
	{"File", []nativeMenuItem{
		nativeCommand(menuOpen),
		nativeCommand(menuReload),
		nativeCommand(menuWatch),
		{},
		nativeCommand(menuOpenProfile),
		nativeCommand(menuCloseProfile),
		nativeCommand(menuBaseProfile),
		nativeCommand(menuCloseBaseProfile),
		{},
		nativeCommand(menuPinBaseline),
		nativeCommand(menuCompare),
		nativeCommand(menuStopCompare),
	}},
	{"Edit", []nativeMenuItem{
		nativeCommand(menuCopy),
	}},
	{"View", []nativeMenuItem{
		nativeCommand(menuSidebar),
		{},
		nativeCommand(menuGoAsm),
		nativeCommand(menuNativeAsm),
		nativeCommand(menuSource),
		nativeCommand(menuDiagnostics),
		{Label: commands[menuInstructionCost].label, Submenu: nativeCostItems},
		{Label: commands[menuX86CPU].label, Submenu: func() []nativeMenuItem { return nativeCPUItems(menuCPUBase, cpuIDs()) }},
		{Label: commands[menuARM64CPU].label, Submenu: func() []nativeMenuItem { return nativeCPUItems(menuARMCPUBase, armCPUIDs) }},
		nativeCommand(menuDependencies),
		nativeCommand(menuTimeline),
		{},
		nativeCommand(menuSyncScroll),
		nativeCommand(menuProfileGraph),
	}},
	{"Go", []nativeMenuItem{
		nativeCommand(menuGoTo),
		nativeCommand(menuFilter),
		{},
		nativeCommand(menuBack),
		nativeCommand(menuForward),
	}},
	{"Window", []nativeMenuItem{
		{Label: "Minimize", Key: "m", Selector: "performMiniaturize:"},
		{Label: "Zoom", Selector: "performZoom:"},
	}},
	{"Help", []nativeMenuItem{
		nativeCommand(menuExamples),
		nativeCommand(menuShortcuts),
	}},
}

// runMenuItem does what a menu item, in the window or the menu bar,
// says.
func (ui *FileUI) runMenuItem(gtx layout.Context, item int) {
	if ui.examples.open && item != menuQuit {
		return
	}
	switch item {
	case menuExamples:
		ui.examples.show(gtx)
	case menuOpen:
		ui.chooseFile()
	case menuOpenProfile:
		ui.chooseProfile()
	case menuPinBaseline:
		ui.pinBaseline()
	case menuCompare:
		if ui.File != nil {
			ui.pick(pickCompare)
		}
	case menuStopCompare:
		ui.setCompare("", nil)
	case menuSidebar:
		ui.showSidebar(ui.Settings.HideSidebar)
	case menuProfileGraph:
		ui.ShowGraph = !ui.ShowGraph
	case menuBaseProfile:
		if ui.Profile != nil {
			ui.pick(pickBaseProfile)
		}
	case menuCloseBaseProfile:
		ui.setBaseProfile("")
		ui.saveSessionState()
	case menuCloseProfile:
		ui.profilePath, ui.baseProfilePath, ui.profileSample = "", "", ""
		ui.loadProfile()
	case menuReload:
		ui.reload()
	case menuWatch:
		ui.setWatch(!ui.Config.Watch)
	case menuCopy:
		if code := ui.activeCode(); code != nil && code.Code != nil {
			ui.writeClipboardText(gtx, code.SelectedText(), "Copied selection")
		}
	case menuBack:
		ui.navigateBack()
	case menuForward:
		ui.navigateForward()
	case menuSettings:
		ui.openSettings()
	case menuShortcuts:
		ui.Shortcuts.Open = true
	case menuQuit:
		ui.quit()
	case menuGoAsm:
		ui.toggleColumn(&ui.ShowGoAsm)
	case menuNativeAsm:
		ui.toggleColumn(&ui.ShowNativeAsm)
	case menuSource:
		ui.toggleColumn(&ui.ShowSource)
	case menuDiagnostics:
		ui.applySetting(func(s *AppSettings) { s.HideDiagnostics = !s.HideDiagnostics })
	case menuTimeline:
		ui.saveSetting(func(s *AppSettings) { s.HideTimeline = !s.HideTimeline })
	case menuDependencies:
		ui.ShowDependencies = !ui.ShowDependencies
	case menuSyncScroll:
		ui.applySetting(func(s *AppSettings) { s.SyncScroll = !s.SyncScroll })
	case menuGoTo:
		ui.QuickOpen.Show(gtx)
	case menuFilter:
		if code := ui.activeCode(); code != nil && (gtx.Focused(code) || gtx.Focused(&ui.Find.Editor)) {
			ui.OpenFind(gtx)
		} else {
			ui.focusFilter(gtx)
		}
	case menuCloseTab:
		ui.closeTab(ui.ActiveTab)
	case menuSort:
		if !ui.QuickOpen.Open && !ui.Shortcuts.Open {
			ui.showPanel(panelFunctions)
			ui.side.Functions.Sort.OpenNumbered()
			gtx.Execute(key.FocusCmd{Tag: &ui.Funcs.List})
		}
	case menuFindNext:
		ui.stepFind(1)
	default:
		if i := item - menuCostBase; i >= 0 && i < len(codeview.Costs) {
			ui.saveSetting(func(s *AppSettings) { s.Cost = codeview.Costs[i].Key })
		} else if i := item - menuCPUBase; i >= 0 && i < len(cpuIDs()) {
			ui.saveSetting(func(s *AppSettings) { s.CPU = cpuIDs()[i] })
			// A macOS menu action can arrive while Settings is open.
			ui.SettingsDialog.CPU.Selected = -1
		} else if i := item - menuARMCPUBase; i >= 0 && i < len(armCPUIDs) {
			ui.saveSetting(func(s *AppSettings) { s.ARM64CPU = armCPUIDs[i] })
			ui.SettingsDialog.ARM64CPU.Selected = -1
		}
	}
}

// toggleColumn flips a column, unless it is the last one showing.
func (ui *FileUI) toggleColumn(b *widget.Bool) {
	b.Value = !b.Value
	ui.saveColumns(b)
}

func (ui *FileUI) saveColumns(b *widget.Bool) {
	if !ui.ShowGoAsm.Value && !ui.ShowNativeAsm.Value && !ui.ShowSource.Value {
		b.Value = true
	}
	ui.saveSetting(func(s *AppSettings) {
		s.HideDiagnostics = !ui.ShowDiagnostics.Value
		s.ShowGoAsm, s.ShowNativeAsm, s.ShowSource = ui.ShowGoAsm.Value, ui.ShowNativeAsm.Value, ui.ShowSource.Value
	})
}

type menuState struct{ checked, enabled bool }

func (ui *FileUI) commandStates() map[int]menuState {
	selection := ""
	if code := ui.activeCode(); code != nil && code.Code != nil {
		selection = code.SelectedText()
	}
	return map[int]menuState{
		menuReload:           {false, ui.currentPath() != ""},
		menuWatch:            {ui.Config.Watch, true},
		menuOpenProfile:      {false, ui.File != nil},
		menuCloseProfile:     {false, ui.loadingProfile != nil || ui.Profile != nil || ui.profilePath != ""},
		menuBaseProfile:      {false, ui.Profile != nil},
		menuCloseBaseProfile: {false, ui.loadingBase != nil || ui.BaseProfile != nil || ui.baseProfilePath != ""},
		menuPinBaseline:      {false, ui.File != nil && !ui.pickerOpen},
		menuCompare:          {false, ui.File != nil},
		menuStopCompare:      {false, ui.Compare.canStop()},
		menuProfileGraph:     {ui.ShowGraph, ui.Profile != nil},
		menuSidebar:          {!ui.Settings.HideSidebar, true},
		menuCopy:             {false, selection != ""},
		menuBack:             {false, ui.Navigation.CanBack()},
		menuForward:          {false, ui.Navigation.CanForward()},
		menuGoAsm:            {ui.ShowGoAsm.Value, true},
		menuNativeAsm:        {ui.ShowNativeAsm.Value, true},
		menuSource:           {ui.ShowSource.Value, true},
		menuDiagnostics:      {!ui.Settings.HideDiagnostics, true},
		menuSyncScroll:       {ui.Settings.SyncScroll, true},
		menuDependencies:     {ui.ShowDependencies, true},
		menuTimeline:         {!ui.Settings.HideTimeline, true},
	}
}

// handleMenuBar runs the items chosen in the menu bar since the last
// frame and updates its checkmarks and disabled items.
func (ui *FileUI) handleMenuBar(gtx layout.Context) {
	if !nativeMenu {
		return
	}
	for _, item := range ui.menuQueue {
		ui.runMenuItem(gtx, item)
	}
	ui.menuQueue = ui.menuQueue[:0]

	states := ui.commandStates()
	for i, cost := range codeview.Costs {
		states[menuCostBase+i] = menuState{cost.Key == ui.Settings.Cost, true}
	}
	for i, id := range cpuIDs() {
		states[menuCPUBase+i] = menuState{id == ui.Settings.CPU, true}
	}
	for i, id := range armCPUIDs {
		states[menuARMCPUBase+i] = menuState{id == ui.Settings.ARM64CPU, true}
	}
	if ui.menuStates == nil {
		ui.menuStates = map[int]uint8{}
	}
	for tag, st := range states {
		packed := uint8(0)
		if st.checked {
			packed |= 1
		}
		if st.enabled {
			packed |= 2
		}
		if old, ok := ui.menuStates[tag]; !ok || old != packed {
			ui.menuStates[tag] = packed
			setMenuState(tag, st.checked, st.enabled)
		}
	}
}

// App menu items, in the order appMenuItems lists them.
const (
	menuOpen = iota
	menuReload
	menuWatch
	menuOpenProfile
	menuCloseProfile
	menuBaseProfile
	menuCloseBaseProfile
	menuPinBaseline
	menuCompare
	menuStopCompare
	menuProfileGraph
	menuInstructionCost
	menuX86CPU
	menuARM64CPU
	menuDependencies
	menuTimeline
	sepFile
	menuCopy
	menuBack
	menuForward
	sepGo
	menuSettings
	menuShortcuts
	menuExamples
	sepApp
	menuQuit
)

func (ui *FileUI) appMenuItems() []gui.MenuItem {
	switch ui.submenu {
	case menuCPUBase, menuARMCPUBase:
		tag, ids, selected := menuX86CPU, cpuIDs(), ui.Settings.CPU
		if ui.submenu == menuARMCPUBase {
			tag, ids, selected = menuARM64CPU, armCPUIDs, ui.Settings.ARM64CPU
		}
		items := []gui.MenuItem{{Label: "‹  " + commands[tag].label}, {Separator: true}}
		for _, id := range ids {
			items = append(items, gui.MenuItem{Label: cpuLabel(id), Checked: selected == id})
		}
		return items
	case menuCostBase:
		items := []gui.MenuItem{{Label: "‹  Instruction Cost"}, {Separator: true}}
		for _, cost := range codeview.Costs {
			items = append(items, gui.MenuItem{Label: cost.Label, Checked: ui.Settings.Cost == cost.Key})
		}
		return items
	}

	states := ui.commandStates()
	items := make([]gui.MenuItem, menuQuit+1)
	for tag := range items {
		c := commands[tag]
		item := gui.MenuItem{Label: c.label, Separator: c.label == ""}
		if state, ok := states[tag]; ok {
			item.Checked = state.checked
			item.Disabled = !state.enabled
		}
		if c.key != "" {
			item.Shortcut = commandShortcut(tag)
		}
		items[tag] = item
	}
	items[menuInstructionCost].Shortcut = "›"
	items[menuX86CPU].Shortcut = "›"
	items[menuARM64CPU].Shortcut = "›"
	items[menuCopy].Shortcut = shortcut("C")
	items[menuBack].Shortcut = altShortcut("←")
	items[menuForward].Shortcut = altShortcut("→")
	items[menuShortcuts].Shortcut = "?"
	return items
}

func (ui *FileUI) handleAppMenu(gtx layout.Context) {
	item, ok := ui.AppMenu.Update(gtx)
	if !ok {
		if !ui.AppMenu.Open {
			ui.submenu = 0
		}
		return
	}
	// The in-window menu shows the choices in place so they also fit
	// when the window is too narrow for a second popup.
	if base := ui.submenu; base != 0 {
		ui.submenu = 0
		if item == 0 {
			ui.AppMenu.Open = true
			return
		}
		item = base + item - 2 // skip the back row and separator
	} else {
		switch item {
		case menuInstructionCost:
			ui.submenu = menuCostBase
		case menuX86CPU:
			ui.submenu = menuCPUBase
		case menuARM64CPU:
			ui.submenu = menuARMCPUBase
		default:
			ui.runMenuItem(gtx, item)
			return
		}
		ui.AppMenu.Open = true
		return
	}
	ui.runMenuItem(gtx, item)
}

package app

import (
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestDiscardDocumentTaskAfterReload(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	file := navigationTestFile{[]disasm.Func{navigationTestFunc("f")}}
	ui.SetFile(file)
	ui.completed = make(chan func())
	ui.runDocumentTask(func() func() { return func() { t.Error("applied stale result") } })
	apply := <-ui.completed
	ui.SetFile(file)
	apply()
}

type previewLoad struct {
	name  string
	loads chan string
}

func (f previewLoad) Name() string { return f.name }
func (f previewLoad) Load(disasm.Options) (*disasm.Code, error) {
	f.loads <- f.name
	return &disasm.Code{Name: f.name}, nil
}

func TestCoalescePreviewLoads(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.SetFile(navigationTestFile{})
	ui.completed = make(chan func())
	loads := make(chan string, 3)
	for _, name := range []string{"a", "b", "c"} {
		ui.previewTab(previewLoad{name, loads})
	}
	if got := <-loads; got != "a" {
		t.Fatal(got)
	}
	select {
	case got := <-loads:
		t.Fatalf("started obsolete preview %s", got)
	default:
	}
	(<-ui.completed)()
	if got := <-loads; got != "c" {
		t.Fatal(got)
	}
	(<-ui.completed)()
	if !ui.activeCode().Loaded() {
		t.Fatal("latest preview did not load")
	}
}

func TestReplaceDocumentDropsListingState(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Config.Path = t.TempDir() + "/a"
	file := navigationTestFile{[]disasm.Func{sameNameFunc(16)}}
	ui.SetFile(file)
	ui.Find.Editor.SetText("RET")
	ui.refreshFind(ui.activeCode().Code)
	ui.openCall = disasm.Ref(file.funcs[0])
	ui.Config.Path = t.TempDir() + "/b"
	ui.SetFile(file)
	if ui.Find.code != nil || len(ui.Find.matches) != 0 || ui.openCall.Name != "" {
		t.Fatal("old listing still referenced")
	}
	if ui.Find.Editor.Text() != "RET" {
		t.Fatal("lost search text")
	}
}

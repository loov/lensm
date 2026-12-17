package gui

import (
	"os"
	"testing"
)

type named string

func (n named) Name() string { return string(n) }

func TestQuickOpenCountsAddressAgainstResultLimit(t *testing.T) {
	q := QuickOpen[named]{Lookup: func(string) (named, bool) { return "target", true }}
	q.Editor.SetText("0x1")
	items := make([]named, quickOpenLimit)
	for i := range items {
		items[i] = "f0x1"
	}
	q.SetItems(items)
	if len(q.Results) != quickOpenLimit || q.Results[0] != "target" {
		t.Fatalf("results = %v", q.Results)
	}
}

func TestFilterList(t *testing.T) {
	list := &FilterList[named]{}
	list.SetItems([]named{"main.main", "runtime.Main", "fmt.Println"})
	for filter, want := range map[string]int{
		"":         3,
		"MAIN":     2,
		"main.m":   1,
		"^runtime": 1,
		"(":        1, // invalid regexp keeps the previous list
	} {
		list.SetFilter("^runtime")
		list.SetFilter(filter)
		if len(list.Filtered) != want {
			t.Errorf("filter %q: %d matches, want %d", filter, len(list.Filtered), want)
		}
	}
}

func BenchmarkFilter(b *testing.B) {
	data, err := os.ReadFile("/usr/share/dict/words")
	if err != nil {
		b.Skip(err)
	}
	var items []named
	for i, start := 0, 0; i < len(data); i++ {
		if data[i] == '\n' {
			items = append(items, named(data[start:i]))
			start = i + 1
		}
	}
	list := &FilterList[named]{}
	list.SetItems(items)
	for b.Loop() {
		list.SetFilter("runtime")
	}
}

func TestInvalidFilterDropsPreviousFile(t *testing.T) {
	list := NewFilterList[named]()
	list.SetItems([]named{"old"})
	list.SetFilter("[")
	list.SetItems([]named{"new"})
	if list.FilterError == "" || len(list.Filtered) != 0 || list.SelectedItem != "" {
		t.Fatalf("invalid filter kept %q, selected %q", list.Filtered, list.SelectedItem)
	}
	list.SetFilter("")
	if len(list.Filtered) != 1 || list.Filtered[0] != "new" {
		t.Fatalf("corrected filter returned %q", list.Filtered)
	}
}

func TestQuickOpenReleasesRemovedItems(t *testing.T) {
	var q QuickOpen[named]
	q.SetItems([]named{"one", "two"})
	old := q.Results
	q.SetItems([]named{"three"})
	if old[1] != "" {
		t.Fatalf("retained %q", old[1])
	}
}

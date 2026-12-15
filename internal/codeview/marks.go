package codeview

// MarkTitles name the marks in disasm.Marks order.
var MarkTitles = [...]string{"Spills", "Reloads", "Bounds checks", "Allocations", "Write barriers"}

// NoteTitles name the compiler note kinds in disasm.NoteKinds order.
var NoteTitles = [...]string{"Escapes", "Leaking parameters", "Inlining", "Bounds checks", "Nil checks", "Copies"}

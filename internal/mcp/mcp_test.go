package mcp

import (
	"bufio"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

// TestAppServerSetFileClosesReplacedFile checks that SetFile serves the
// new file and closes the old one once no request holds it.
func TestAppServerSetFileClosesReplacedFile(t *testing.T) {
	server := &AppServer{}
	old := &closeCounter{}
	server.SetFile("old", old, nil)

	session, release := server.acquireSession()
	server.SetFile("new", emptyFile{}, nil)
	if session.File != old {
		t.Fatal("request lost its session")
	}
	time.Sleep(10 * time.Millisecond)
	if old.closed.Load() != 0 {
		t.Fatal("old file closed while a request used it")
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	for old.closed.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("old file never closed")
		}
		time.Sleep(time.Millisecond)
	}

	server.SetFile("", nil, nil)
	if session, release := server.acquireSession(); session != nil {
		t.Fatal("SetFile(nil) kept a session")
	} else {
		release()
	}
}

func TestCloseWaitsForReplacedFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := &AppServer{}
		old := &closeCounter{}
		server.SetFile("old", old, nil)
		_, release := server.acquireSession()
		server.SetFile("new", emptyFile{}, nil)
		done := make(chan struct{})
		go func() {
			server.Close()
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Error("Close returned before an old request finished")
		default:
		}
		release()
		<-done
		if old.closed.Load() != 1 {
			t.Error("Close did not close the retired file exactly once")
		}
	})
}

func TestMCPHandleHTTPRejectsRebinding(t *testing.T) {
	server := &AppServer{}

	cases := []struct {
		name   string
		host   string
		origin string
		status int
	}{
		{name: "loopback ip", host: "127.0.0.1:7077", status: 204},
		{name: "localhost", host: "localhost:7077", status: 204},
		{name: "ipv6 loopback", host: "[::1]:7077", status: 204},
		{name: "rebound host", host: "evil.example.com:7077", status: 403},
		{name: "loopback origin", host: "127.0.0.1:7077", origin: "http://localhost:8000", status: 403},
		{name: "cross-site origin", host: "127.0.0.1:7077", origin: "https://evil.example.com", status: 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("OPTIONS", "http://placeholder/", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			server.handleHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
		})
	}
}

func TestMCPHandleHTTPParseErrorHasNullID(t *testing.T) {
	server := &AppServer{}
	req := httptest.NewRequest("POST", "http://127.0.0.1:7077/mcp", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	server.handleHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"id":null`) {
		t.Fatalf("parse error response missing null id: %s", rec.Body.String())
	}
}

func TestMCPToolCallWithoutFile(t *testing.T) {
	server := &mcpServer{}
	result, rpcErr := server.handleToolCall(json.RawMessage(`{"name":"list_functions"}`))
	if rpcErr != nil {
		t.Fatal(rpcErr.Message)
	}
	toolResult, ok := result.(mcpToolResult)
	if !ok {
		t.Fatalf("result type = %T", result)
	}
	if !toolResult.IsError {
		t.Fatal("tool result is not marked as error")
	}
}

// emptyFile is a disasm.File with no functions, for tests that need a
// stand-in session without building a binary.
type emptyFile struct{}

func (emptyFile) Close() error         { return nil }
func (emptyFile) Funcs() []disasm.Func { return nil }

type closeCounter struct {
	emptyFile
	closed atomic.Int32
}

func (f *closeCounter) Close() error {
	f.closed.Add(1)
	return nil
}

func TestMCPIgnoresResponses(t *testing.T) {
	server := &mcpServer{}
	if _, ok := server.handle(rpcMessage{ID: json.RawMessage("4"), Result: map[string]any{}}); ok {
		t.Fatal("replied to a response")
	}
	if _, ok := server.handle(rpcMessage{Method: "notifications/initialized"}); ok {
		t.Fatal("replied to a notification")
	}
	if _, ok := server.handle(rpcMessage{ID: json.RawMessage("5"), Method: "ping"}); !ok {
		t.Fatal("no reply to ping")
	}
}

func TestMCPRejectsUnknownArguments(t *testing.T) {
	server := &mcpServer{session: &Session{File: emptyFile{}}}
	result, rpcErr := server.handleToolCall(json.RawMessage(`{"name":"get_function","arguments":{"name":"f","contxt":5}}`))
	if rpcErr != nil {
		t.Fatal(rpcErr.Message)
	}
	if r := result.(mcpToolResult); !r.IsError || !strings.Contains(r.Content[0].Text, "contxt") {
		t.Fatalf("want an error naming contxt, got %+v", r)
	}
}

// codeFile is a disasm.File with one function f of three instructions.
type codeFile struct{ emptyFile }

type codeFunc struct{}

func (codeFile) Funcs() []disasm.Func { return []disasm.Func{codeFunc{}} }

func TestCommentAcrossReload(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	open := func() *comments.Store {
		store, err := comments.Open("", bin)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	app := &AppServer{}
	defer app.Close()
	app.SetFile(bin, codeFile{}, open())
	old, release := app.acquireSession()
	defer release()
	current := open()
	app.SetFile(bin, codeFile{}, current)
	request := mcpServer{session: old, app: app}
	if _, err := request.toolSetComment(json.RawMessage(`{"name":"f","view":"go_asm","pc":16,"text":"note"}`)); err != nil {
		t.Fatal(err)
	}
	if got := current.ForAsm("f", comments.ViewGoAsm, 16); got != "note" {
		t.Errorf("reloaded comment = %q", got)
	}
	app.SetFile(bin, namesakeFile{}, open())
	if _, err := request.toolSetComment(json.RawMessage(`{"name":"f","view":"go_asm","pc":16,"text":"changed"}`)); err == nil {
		t.Error("added a comment for a PC missing from the new build")
	}
	if got := open().ForAsm("f", comments.ViewGoAsm, 16); got != "note" {
		t.Errorf("stale request changed comment to %q", got)
	}
}

func (codeFunc) Name() string { return "f" }
func (codeFunc) Load(opts disasm.Options) (*disasm.Code, error) {
	code := &disasm.Code{Name: "f", File: "f.go", Insts: []disasm.Inst{
		{PC: 0x10, Text: "MOVQ AX, BX", NativeText: "mov rbx, rax", File: "f.go", Line: 1},
		{},
		{PC: 0x14, Text: "RET", NativeText: "ret", File: "g.go", Line: 2},
	}}
	if opts.Context >= 3 {
		code.Source = []disasm.Source{{File: "f.go", Blocks: []disasm.SourceBlock{
			{From: 1, To: 3, Lines: []string{"func f() {}", "// context"}},
		}}}
	}
	if opts.Context >= 8 {
		code.Source[0].Blocks = append(code.Source[0].Blocks, disasm.SourceBlock{
			From: 8, To: 9, Lines: []string{"// wider context"},
		})
	}
	return code, nil
}

func TestMCPGetFunctionPages(t *testing.T) {
	server := &mcpServer{session: &Session{File: codeFile{}}}
	get := func(args string) FunctionCodeDTO {
		t.Helper()
		result, rpcErr := server.handleToolCall(json.RawMessage(`{"name":"get_function","arguments":` + args + `}`))
		if rpcErr != nil {
			t.Fatal(rpcErr.Message)
		}
		r := result.(mcpToolResult)
		if r.IsError {
			t.Fatal(r.Content[0].Text)
		}
		return r.StructuredContent.(FunctionCodeDTO)
	}

	all := get(`{"name":"f"}`)
	if all.AsmTotal != 2 || len(all.Asm) != 2 || all.Truncated {
		t.Fatalf("want two instructions without the spacer, got %+v", all)
	}
	if all.Asm[0].File != "" || all.Asm[1].File != "g.go" {
		t.Errorf("file should only be set when it differs from f.go: %+v", all.Asm)
	}

	page := get(`{"name":"f","views":["native_asm"],"offset":1,"limit":1}`)
	if page.AsmOffset != 1 || len(page.Asm) != 1 || page.Asm[0].Index != 2 || page.Asm[0].Native != "ret" || page.Asm[0].Go != "" || page.Truncated {
		t.Fatalf("want only ret in native syntax, got %+v", page.Asm)
	}

	first := get(`{"name":"f","limit":1}`)
	if !first.Truncated || len(first.Asm) != 1 {
		t.Fatalf("want a truncated first page, got %+v", first)
	}
}

func TestParsePC(t *testing.T) {
	for _, tc := range []struct {
		in     string
		pc     uint64
		ok     bool
		hasErr bool
	}{
		{in: ``},
		{in: `null`},
		{in: `16`, pc: 16, ok: true},
		{in: `"0x10"`, pc: 16, ok: true},
		{in: `"16"`, pc: 16, ok: true},
		{in: `"-1"`, ok: true, hasErr: true},
		{in: `1.5`, ok: true, hasErr: true},
		{in: `"0x"`, ok: true, hasErr: true},
		{in: `-3`, ok: true, hasErr: true},
	} {
		pc, ok, err := parsePC(json.RawMessage(tc.in))
		if pc != tc.pc || ok != tc.ok || (err != nil) != tc.hasErr {
			t.Errorf("parsePC(%s) = %d, %v, %v", tc.in, pc, ok, err)
		}
	}
}

// TestMCPSetComment checks that set_comment only accepts positions the
// function has, and that an accepted comment comes back.
func TestMCPSetComment(t *testing.T) {
	store, err := comments.Open(filepath.Join(t.TempDir(), "c.json"), "bin")
	if err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{session: &Session{File: codeFile{}, Comments: store}}
	call := func(args string) mcpToolResult {
		t.Helper()
		result, rpcErr := server.handleToolCall(json.RawMessage(`{"name":"set_comment","arguments":` + args + `}`))
		if rpcErr != nil {
			t.Fatal(rpcErr.Message)
		}
		return result.(mcpToolResult)
	}
	for _, bad := range []string{
		`{"name":"f","view":"go_asm","pc":"0x11","text":"x"}`,
		`{"name":"f","view":"go_asm","text":"x"}`,
		`{"name":"f","view":"source","file":"f.go","line":9,"text":"x"}`,
		`{"name":"missing","view":"go_asm","pc":16,"text":"x"}`,
	} {
		if r := call(bad); !r.IsError {
			t.Errorf("set_comment %s succeeded", bad)
		}
	}
	if r := call(`{"name":"f","view":"native_asm","pc":"0x14","text":"returns"}`); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	if r := call(`{"name":"f","view":"source","file":"f.go","line":2,"text":"context"}`); r.IsError {
		t.Fatal(r.Content)
	}
	if r := call(`{"name":"f","view":"source","file":"f.go","line":8,"text":"wide"}`); r.IsError {
		t.Fatal(r.Content)
	}
	if err := store.SetSource("f", "f.go", 9, "wider context"); err != nil {
		t.Fatal(err)
	}
	if r := call(`{"name":"f","view":"source","file":"f.go","line":9,"text":""}`); r.IsError || store.ForSource("f", "f.go", 9) != "" {
		t.Fatalf("deleting existing comment: %+v", r)
	}
	for _, name := range []string{"f", "removed"} {
		if err := store.SetAsm(name, comments.ViewGoAsm, 0x99, "old"); err != nil {
			t.Fatal(err)
		}
		args := `{"name":"` + name + `","view":"go_asm","pc":"0x99","text":""}`
		if r := call(args); r.IsError || store.ForAsm(name, comments.ViewGoAsm, 0x99) != "" {
			t.Fatalf("deleting old PC in %s: %+v", name, r)
		}
		if !call(args).IsError {
			t.Fatal("accepted nonexistent PC with no stored comment")
		}
	}
	for _, args := range []string{
		`{"name":"f","view":"native_asm","pc":"0x14"}`,
		`{"name":"f","view":"native_asm","pc":"0x14","text":null}`,
	} {
		if !call(args).IsError {
			t.Errorf("accepted missing text in %s", args)
		}
	}
	if got := store.ForAsm("f", comments.ViewNativeAsm, 0x14); got != "returns" {
		t.Fatalf("stored comment = %q", got)
	}
}

// TestMCPServeStdio runs the stdio loop: one reply per request, none for
// a notification, and a parse error with a null id.
func TestMCPServeStdio(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`not json`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
	}, "\n")
	var out strings.Builder
	server := &mcpServer{out: bufio.NewWriter(&out)}
	if err := server.serve(strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	var replies []rpcMessage
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var msg rpcMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		replies = append(replies, msg)
	}
	if !strings.Contains(strings.SplitN(out.String(), "\n", 2)[0], "native_asm holds reconstructed statements") {
		t.Error("initialize omitted wasm statement guidance")
	}
	if len(replies) != 4 {
		t.Fatalf("%d replies, want 4: %s", len(replies), out.String())
	}
	if string(replies[2].ID) != "null" || replies[2].Error == nil || replies[2].Error.Code != -32700 {
		t.Errorf("parse error reply = %+v", replies[2])
	}
	if replies[3].Error == nil || replies[3].Error.Code != -32601 {
		t.Errorf("unknown method reply = %+v", replies[3])
	}
}

type namesakeFile struct{ emptyFile }
type namesake uint64

func (namesakeFile) Funcs() []disasm.Func   { return []disasm.Func{namesake(16), namesake(32)} }
func (namesake) Name() string               { return "f" }
func (fn namesake) Range() (uint64, uint64) { return uint64(fn), 8 }
func (fn namesake) Load(disasm.Options) (*disasm.Code, error) {
	return &disasm.Code{Name: "f", Source: []disasm.Source{{File: "f.go", Blocks: []disasm.SourceBlock{{From: int(fn), To: int(fn) + 1, Lines: []string{"return"}}}}}, Insts: []disasm.Inst{{PC: uint64(fn) + 4, Text: "RET"}}}, nil
}

func TestMCPNamesake(t *testing.T) {
	store, err := comments.Open(filepath.Join(t.TempDir(), "c.json"), "bin")
	if err != nil {
		t.Fatal(err)
	}
	s := mcpServer{session: &Session{File: namesakeFile{}, Comments: store}}
	if _, err := s.toolSetComment(json.RawMessage(`{"name":"f","view":"go_asm","pc":"0x24","text":"second"}`)); err != nil {
		t.Fatal(err)
	}
	page, err := s.toolListFunctions(json.RawMessage(`{"offset":1}`))
	if err != nil {
		t.Fatal(err)
	}
	entries, ok := page.(map[string]any)["entries"].([]string)
	if !ok || len(entries) != 1 || entries[0] != "0x20" {
		t.Fatalf("entries %v", entries)
	}
	got, err := s.toolGetFunction(json.RawMessage(`{"name":"f","entry":"0x20"}`))
	if err != nil {
		t.Fatal(err)
	}
	if row := got.(FunctionCodeDTO).Asm[0]; row.GoComment != "second" {
		t.Fatalf("wrong listing %+v", row)
	}
	for _, entry := range []string{"0", "48"} {
		if _, err := s.toolGetFunction(json.RawMessage(`{"name":"f","entry":` + entry + `}`)); err == nil {
			t.Errorf("accepted a missing entry %s", entry)
		}
	}
	ref := disasm.FuncRef{Name: "f", Entry: 48}
	if disasm.Resolve(s.session.File, ref) != namesake(16) || disasm.ResolveExact(s.session.File, ref) != nil {
		t.Error("only best-effort resolution should return the first match")
	}
}

func TestSourceCommentBody(t *testing.T) {
	store, err := comments.Open(filepath.Join(t.TempDir(), "comments.json"), "bin")
	if err != nil {
		t.Fatal(err)
	}
	s := mcpServer{session: &Session{File: namesakeFile{}, Comments: store}}
	for _, tc := range []struct {
		entry string
		valid bool
	}{{"", true}, {`"entry":0,`, false}, {`"entry":16,`, false}, {`"entry":"0x20",`, true}} {
		_, err := s.toolSetComment(json.RawMessage(`{` + tc.entry + `"name":"f","view":"source","file":"f.go","line":32,"text":"second"}`))
		if (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
	}
	if got := store.All()[0].Entry; got != 32 {
		t.Fatal(got)
	}
}

func TestDeleteMovedSourceComment(t *testing.T) {
	store, err := comments.Open(t.TempDir()+"/comments.json", "bin")
	if err != nil {
		t.Fatal(err)
	}
	s := mcpServer{session: &Session{File: namesakeFile{}, Comments: store}}
	if err := store.Set(comments.Coord{Function: "f", File: "f.go", Line: 32, Entry: 48, View: comments.ViewSource}, "old"); err != nil {
		t.Fatal(err)
	}
	_, err = s.toolSetComment(json.RawMessage(`{"name":"f","view":"source","file":"f.go","line":32,"entry":48,"text":""}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(store.All()) != 0 {
		t.Fatal("comment still present")
	}
	if _, err = s.toolSetComment(json.RawMessage(`{"name":"f","view":"source","file":"f.go","line":32,"entry":48,"text":"new"}`)); err == nil {
		t.Fatal("accepted a new comment at a stale entry")
	}
}

func TestOrphanSourceComment(t *testing.T) {
	path := t.TempDir() + "/comments.json"
	store, err := comments.Open(path, "bin")
	if err != nil {
		t.Fatal(err)
	}
	s := mcpServer{session: &Session{File: namesakeFile{}, Comments: store}}
	other, err := comments.Open(path, "bin")
	if err != nil {
		t.Fatal(err)
	}
	c := comments.Coord{Function: "removed", File: "f.go", Line: 32, Entry: 32, View: comments.ViewSource}
	if err := other.Set(c, "old"); err != nil {
		t.Fatal(err)
	}
	set := func(args string) error {
		_, err := s.toolSetComment(json.RawMessage(`{"name":"removed","view":"source","file":"f.go","line":32,` + args + `}`))
		return err
	}
	if set(`"entry":48,"text":""`) == nil {
		t.Fatal("deleted unrelated entry")
	}
	if set(`"text":"edit"`) == nil {
		t.Fatal("edited missing function")
	}
	if err := set(`"text":""`); err != nil {
		t.Fatal(err)
	}
	if got := store.All(); len(got) != 0 {
		t.Fatal(got)
	}
}

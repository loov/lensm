package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

const mcpProtocolVersion = "2025-06-18"
const defaultMCPSourceContext = 3

// maxMCPSourceContext bounds the per-call context: an unbounded value
// overflows the line-range arithmetic and panics with a slice bounds
// error, letting one request kill the stdio server.
const maxMCPSourceContext = 1000

// defaultMCPAsmLimit is the page size for get_function's instructions.
// runtime.schedule is about 2000; a page of 500 keeps a response near
// 50 KB.
const defaultMCPAsmLimit = 500

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type mcpTool struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description"`
	InputSchema any    `json:"inputSchema"`
}

type mcpToolResult struct {
	Content           []mcpTextContent `json:"content"`
	StructuredContent any              `json:"structuredContent,omitempty"`
	IsError           bool             `json:"isError,omitempty"`
}

type mcpTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpServer struct {
	app     *AppServer
	session *Session
	out     *bufio.Writer
}

func RunCommand(args []string) int {
	fs := flag.NewFlagSet("lensm mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	commentsPath := fs.String("comments", "", "comments sidecar path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: lensm mcp [-comments path] <exePath>")
		return 2
	}

	session, err := OpenSession(fs.Arg(0), *commentsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer session.Close()

	server := &mcpServer{
		session: session,
		out:     bufio.NewWriter(os.Stdout),
	}
	if err := server.serve(os.Stdin); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func (server *mcpServer) serve(input io.Reader) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			_ = server.writeMessage(rpcMessage{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		response, ok := server.handle(msg)
		if ok {
			if err := server.writeMessage(response); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func (server *mcpServer) writeMessage(msg rpcMessage) error {
	msg.JSONRPC = "2.0"
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := server.out.Write(data); err != nil {
		return err
	}
	if err := server.out.WriteByte('\n'); err != nil {
		return err
	}
	return server.out.Flush()
}

// handle answers a request. Notifications (no id) and responses from
// the client (no method) get no reply.
func (server *mcpServer) handle(msg rpcMessage) (rpcMessage, bool) {
	if len(msg.ID) == 0 || msg.Method == "" {
		return rpcMessage{}, false
	}
	response := rpcMessage{JSONRPC: "2.0", ID: msg.ID}
	result, err := server.handleRequest(msg.Method, msg.Params)
	if err != nil {
		response.Error = err
		return response, true
	}
	response.Result = result
	return response, true
}

func (server *mcpServer) handleRequest(method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{
					"listChanged": false,
				},
			},
			"serverInfo": map[string]any{
				"name":    "lensm",
				"title":   "lensm",
				"version": "dev",
			},
			"instructions": "Inspect the loaded binary: Go, C, C++, Rust or TinyGo executables and object files, or wasm modules. " +
				"list_functions finds names, get_function returns source, assembly and the mapping between them, " +
				"and set_comment/get_comments annotate lines and instructions. " +
				"go_asm is Go assembler syntax for any compiled language; native_asm is the platform's own syntax. " +
				"For Thumb, AVR and Xtensa both hold the same native text; for wasm, go_asm holds the text format and native_asm holds reconstructed statements and comments.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools()}, nil
	case "tools/call":
		return server.handleToolCall(params)
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found"}
	}
}

func (server *mcpServer) handleToolCall(params json.RawMessage) (any, *rpcError) {
	var req struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := decodeJSON(params, &req); err != nil {
		return nil, invalidParams(err)
	}
	if len(req.Arguments) == 0 {
		req.Arguments = []byte("{}")
	}
	if server.session == nil {
		return toolError(errors.New("no executable loaded")), nil
	}

	var (
		result any
		err    error
	)
	switch req.Name {
	case "list_functions":
		result, err = server.toolListFunctions(req.Arguments)
	case "get_function":
		result, err = server.toolGetFunction(req.Arguments)
	case "set_comment":
		result, err = server.toolSetComment(req.Arguments)
	case "get_comments":
		result, err = server.toolGetComments(req.Arguments)
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown tool: " + req.Name}
	}
	if err != nil {
		return toolError(err), nil
	}
	return toolSuccess(result), nil
}

func (server *mcpServer) toolListFunctions(args json.RawMessage) (any, error) {
	var req struct {
		Filter string `json:"filter"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
	}
	if err := decodeArgs(args, &req); err != nil {
		return nil, err
	}
	if req.Limit <= 0 {
		req.Limit = 100
	}
	if req.Limit > 1000 {
		req.Limit = 1000
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	var rx *regexp.Regexp
	if req.Filter != "" {
		var err error
		rx, err = regexp.Compile("(?i)" + req.Filter)
		if err != nil {
			return nil, err
		}
	}

	var page, entries []string
	total := 0
	for _, fn := range server.session.Funcs() {
		if rx != nil && !rx.MatchString(fn.Name()) {
			continue
		}
		if total >= req.Offset && len(page) < req.Limit {
			page = append(page, fn.Name())
			entry := ""
			if pc := disasm.Ref(fn).Entry; pc != 0 {
				entry = comments.FormatPC(pc)
			}
			entries = append(entries, entry)
		}
		total++
	}
	return map[string]any{
		"binary":    server.session.Path,
		"functions": page,
		"entries":   entries,
		"total":     total,
		"offset":    req.Offset,
		"limit":     req.Limit,
	}, nil
}

func (server *mcpServer) toolGetFunction(args json.RawMessage) (any, error) {
	var req struct {
		Name    string          `json:"name"`
		Context *int            `json:"context"`
		Entry   json.RawMessage `json:"entry"`
		Views   []comments.View `json:"views"`
		Offset  int             `json:"offset"`
		Limit   *int            `json:"limit"`
	}
	if err := decodeArgs(args, &req); err != nil {
		return nil, err
	}
	if req.Name == "" {
		return nil, errors.New("name is required")
	}
	context := defaultMCPSourceContext
	if req.Context != nil {
		context = *req.Context
	}
	if context < 0 {
		return nil, errors.New("context must be non-negative")
	}
	if context > maxMCPSourceContext {
		return nil, fmt.Errorf("context must be at most %d", maxMCPSourceContext)
	}
	opts := ExportOptions{Offset: req.Offset, Limit: defaultMCPAsmLimit}
	if req.Limit != nil {
		opts.Limit = *req.Limit
	}
	if opts.Offset < 0 || opts.Limit < 0 {
		return nil, errors.New("offset and limit must be non-negative")
	}
	if len(req.Views) == 0 {
		req.Views = []comments.View{comments.ViewSource, comments.ViewGoAsm, comments.ViewNativeAsm}
	}
	for _, view := range req.Views {
		switch view {
		case comments.ViewSource:
			opts.Source = true
		case comments.ViewGoAsm:
			opts.GoAsm = true
		case comments.ViewNativeAsm:
			opts.NativeAsm = true
		default:
			return nil, fmt.Errorf("unknown view %q", view)
		}
	}
	entry, specified, err := parsePC(req.Entry)
	if err != nil {
		return nil, fmt.Errorf("entry: %w", err)
	}
	var fn disasm.Func
	if specified {
		fn = disasm.ResolveExact(server.session.File, disasm.FuncRef{Name: req.Name, Entry: entry})
		if fn == nil {
			return nil, fmt.Errorf("no function %q at %#x", req.Name, entry)
		}
	} else {
		fn = disasm.FindFunc(server.session.File, req.Name)
	}
	code, err := loadCode(fn, req.Name, context)
	if err != nil {
		return nil, err
	}
	return BuildFunctionCodeDTO(server.session.Path, code, server.session.Comments, opts), nil
}

func (server *mcpServer) toolSetComment(args json.RawMessage) (any, error) {
	var req struct {
		Entry json.RawMessage `json:"entry"`
		Name  string          `json:"name"`
		View  comments.View   `json:"view"`
		File  string          `json:"file"`
		Line  int             `json:"line"`
		PC    json.RawMessage `json:"pc"`
		Text  *string         `json:"text"`
	}
	if err := decodeArgs(args, &req); err != nil {
		return nil, err
	}
	if req.Name == "" {
		return nil, errors.New("name is required")
	}
	if req.Text == nil {
		return nil, errors.New("text is required")
	}
	if server.session.Comments.Path() == "" {
		return nil, errors.New("comments sidecar is unavailable; the comment would not be persisted")
	}
	coord := comments.Coord{Function: req.Name, View: req.View}
	var entrySpecified bool
	switch req.View {
	case comments.ViewSource:
		coord.File, coord.Line = req.File, req.Line
		var err error
		coord.Entry, entrySpecified, err = parsePC(req.Entry)
		if err != nil {
			return nil, fmt.Errorf("entry: %w", err)
		}
	case comments.ViewGoAsm, comments.ViewNativeAsm:
		pc, ok, err := parsePC(req.PC)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("pc is required for asm comments")
		}
		coord.PC = pc
	default:
		return nil, fmt.Errorf("unsupported view %q", req.View)
	}

	// Validate against the same build whose store receives the edit.
	session := server.session
	if app := server.app; app != nil {
		current, release := app.acquireSession()
		defer release()
		if current == nil || current.Path != session.Path || current.Comments.Path() != session.Comments.Path() {
			return nil, errors.New("comment target changed")
		}
		session = current
	}
	// A rebuild can remove the instruction or even the entire function.
	deleting := strings.TrimSpace(*req.Text) == ""
	positionErr := session.checkCommentPosition(&coord, entrySpecified)
	if positionErr != nil && !deleting {
		return nil, positionErr
	}
	if app := server.app; app != nil {
		app.mu.Lock()
		stale := app.session != session
		app.mu.Unlock()
		if stale {
			return nil, errors.New("comment target changed during validation")
		}
	}
	store := session.Comments
	if positionErr != nil {
		deleted, err := store.DeleteStored(coord, entrySpecified)
		if err != nil {
			return nil, err
		}
		if !deleted {
			return nil, positionErr
		}
	} else if err := store.Set(coord, *req.Text); err != nil {
		return nil, err
	}
	if server.app != nil {
		select {
		case server.app.invalidate <- struct{}{}:
		default:
		}
	}
	coord = store.Normalize(coord)
	return map[string]any{
		"comment": coord,
		"deleted": deleting,
		"path":    store.Path(),
	}, nil
}

func (s *Session) checkCommentPosition(c *comments.Coord, entrySpecified bool) error {
	if c.View == comments.ViewSource {
		fn, err := comments.SourceBody(s.File, *c, disasm.Options{Context: maxMCPSourceContext})
		if err != nil {
			return err
		}
		if entrySpecified && (fn == nil || disasm.Ref(fn).Entry != c.Entry) {
			return fmt.Errorf("no matching source line in %q at %#x", c.Function, c.Entry)
		}
		if fn != nil {
			c.Entry = disasm.Ref(fn).Entry
			return nil
		}
		return fmt.Errorf("source line %s:%d is not present in function %q", c.File, c.Line, c.Function)
	}
	fn := disasm.FindFuncAt(s.File, c.Function, c.PC)
	code, err := loadCode(fn, c.Function, defaultMCPSourceContext)
	if err != nil {
		return err
	}
	if !asmPCExists(code, c.View, c.PC) {
		return fmt.Errorf("pc %s is not present in %s for function %q", comments.FormatPC(c.PC), c.View, c.Function)
	}
	return nil
}

func (server *mcpServer) toolGetComments(args json.RawMessage) (any, error) {
	var req struct {
		Name string        `json:"name"`
		View comments.View `json:"view"`
	}
	if err := decodeArgs(args, &req); err != nil {
		return nil, err
	}
	if req.View != "" {
		switch req.View {
		case comments.ViewSource, comments.ViewGoAsm, comments.ViewNativeAsm:
		default:
			return nil, fmt.Errorf("unsupported view %q", req.View)
		}
	}
	return map[string]any{
		"binary":   server.session.Path,
		"path":     server.session.Comments.Path(),
		"comments": server.session.Comments.Filter(req.Name, req.View),
	}, nil
}

func decodeJSON(data []byte, dst any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(dst)
}

// decodeArgs decodes tool arguments, rejecting names the schema doesn't
// list: every schema sets additionalProperties false, and a misspelled
// "contxt" should fail rather than quietly use the default.
func decodeArgs(data []byte, dst any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func parsePC(data json.RawMessage) (uint64, bool, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return 0, false, nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		text = strings.TrimSpace(text)
		pc, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			return 0, true, fmt.Errorf("invalid pc %q", text)
		}
		return pc, true, nil
	}
	var num json.Number
	if err := decodeJSON(data, &num); err != nil {
		return 0, true, fmt.Errorf("invalid pc")
	}
	pc, err := strconv.ParseUint(num.String(), 10, 64)
	if err != nil {
		return 0, true, fmt.Errorf("invalid pc %q", num.String())
	}
	return pc, true, nil
}

func invalidParams(err error) *rpcError {
	return &rpcError{Code: -32602, Message: err.Error()}
}

// toolSuccess returns value as structured content and, as the spec
// asks for older clients, as JSON text. The text is compact: indenting
// a large function added a third to its size.
func toolSuccess(value any) mcpToolResult {
	text, err := json.Marshal(value)
	if err != nil {
		text = fmt.Append(nil, value)
	}
	return mcpToolResult{
		Content: []mcpTextContent{{
			Type: "text",
			Text: string(text),
		}},
		StructuredContent: value,
	}
}

func toolError(err error) mcpToolResult {
	return mcpToolResult{
		Content: []mcpTextContent{{
			Type: "text",
			Text: err.Error(),
		}},
		IsError: true,
	}
}

func mcpTools() []mcpTool {
	return []mcpTool{
		{
			Name:        "list_functions",
			Title:       "List Functions",
			Description: "List function names in the loaded binary, sorted. Pass a name and optionally its corresponding address in entries to get_function. The optional filter is a case-insensitive Go regexp.",
			InputSchema: objectSchema(map[string]any{
				"filter": stringSchema("Optional case-insensitive regexp matched against function names."),
				"limit":  integerSchema("Maximum number of functions to return. Defaults to 100, capped at 1000."),
				"offset": integerSchema("Number of matching functions to skip."),
			}, nil),
		},
		{
			Name:  "get_function",
			Title: "Get Function Code",
			Description: "Return a function's source, its assembly in Go and native syntax, which instructions each source line compiled to, and comments. " +
				"Source comes from the debug info and is missing when the files aren't on this machine. " +
				"A wasm function has no native assembly; the native view gives each row the statement it completes, such as \"l2 = l2 + i32[p0 + l1]\", in statement, and rows that only feed one have none. " +
				"Instructions come in pages of 500; when truncated is set, call again with offset.",
			InputSchema: objectSchema(map[string]any{
				"name":    stringSchema("Exact function name."),
				"entry":   pcSchema("Function entry address from list_functions, to distinguish duplicate names."),
				"context": integerSchema("Number of extra source lines to include before and after referenced lines. Defaults to 3."),
				"views": map[string]any{
					"type":        "array",
					"description": "Views to include. Defaults to all three.",
					"items": enumSchema("A code view.", []string{
						string(comments.ViewSource),
						string(comments.ViewGoAsm),
						string(comments.ViewNativeAsm),
					}),
				},
				"offset": integerSchema("Number of instructions to skip, excluding spacers. Continue at asm_offset plus the returned instruction count. Row indices and jump offsets include spacers."),
				"limit":  integerSchema("Maximum instruction rows to return. Defaults to 500; 0 returns all."),
			}, []string{"name"}),
		},
		{
			Name:        "set_comment",
			Title:       "Set Comment",
			Description: "Set or delete a comment on a source line or an instruction of a function. Comments are saved beside the binary and shown in the lensm window. Empty text deletes the comment.",
			InputSchema: objectSchema(map[string]any{
				"name":  stringSchema("Exact function name."),
				"entry": pcSchema("Function entry from list_functions to select a source comment body."),
				"view": enumSchema("Code view for the comment.", []string{
					string(comments.ViewSource),
					string(comments.ViewGoAsm),
					string(comments.ViewNativeAsm),
				}),
				"file": stringSchema("Source file path. Required for source comments."),
				"line": integerSchema("Source line number. Required for source comments."),
				"pc":   pcSchema("Instruction program counter for asm comments."),
				"text": stringSchema("Comment text. Empty string deletes the comment."),
			}, []string{"name", "view", "text"}),
		},
		{
			Name:        "get_comments",
			Title:       "Get Comments",
			Description: "Return comments, optionally filtered by function name and view.",
			InputSchema: objectSchema(map[string]any{
				"name": stringSchema("Optional exact function name."),
				"view": enumSchema("Optional code view filter.", []string{
					string(comments.ViewSource),
					string(comments.ViewGoAsm),
					string(comments.ViewNativeAsm),
				}),
			}, nil),
		},
	}
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func integerSchema(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func enumSchema(description string, values []string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": values}
}

func pcSchema(description string) map[string]any {
	return map[string]any{
		"description": description + " Accepts an integer or hex string such as 0x1000.",
		"oneOf": []map[string]any{
			{"type": "integer"},
			{"type": "string"},
		},
	}
}

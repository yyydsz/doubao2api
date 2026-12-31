package doubao

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestToolStreamFilterSplitChunksAndMultiCalls(t *testing.T) {
	tools := []ToolDef{
		{Name: "get_weather", Description: "Query weather", Parameters: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`)},
		{Name: "mcp__github__list_issues", Description: "List GitHub issues", Parameters: json.RawMessage(`{"type":"object"}`)},
	}
	f := NewToolStreamFilter(tools, "toolu_")
	chunks := []string{
		"我先查一下",
		"天气和问题。<dou",
		"bao_tool_call>\n{\"name\":\"get_weather\",\"arguments\":{\"city\":\"Shanghai\"}}\n</doubao_to",
		"ol_call>\n<doubao_tool_call>{\"name\":\"mcp__github__list_issues\",\"arguments\":\"{\\\"repo\\\":\\\"demo\\\"}\"}</doubao_tool_call>",
	}
	var text strings.Builder
	for _, c := range chunks {
		text.WriteString(f.Feed(c))
	}
	rem, calls := f.Flush()
	text.WriteString(rem)

	if strings.TrimSpace(text.String()) != "我先查一下天气和问题。" {
		t.Fatalf("unexpected text: %q", text.String())
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d: %+v", len(calls), calls)
	}
	if calls[0].Name != "get_weather" || !strings.HasPrefix(calls[0].ID, "toolu_") {
		t.Fatalf("unexpected call[0]: %+v", calls[0])
	}
	if string(calls[0].Arguments) != `{"city":"Shanghai"}` {
		t.Fatalf("unexpected args[0]: %s", calls[0].Arguments)
	}
	if calls[1].Name != "mcp__github__list_issues" || string(calls[1].Arguments) != `{"repo":"demo"}` {
		t.Fatalf("unexpected call[1]: %+v", calls[1])
	}
}

func TestBuildBodyWithToolsAndToolResults(t *testing.T) {
	req := &ChatRequest{
		Model: "minimax-m4",
		Messages: []Msg{
			{Role: "user", Content: json.RawMessage(`"查北京天气"`)},
			{Role: "assistant", Content: json.RawMessage(`""`), ToolCalls: []OpenAIToolCall{{
				ID: "call_1", Type: "function",
				Function: struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				}{Name: "get_weather", Arguments: `{"city":"Beijing"}`},
			}}},
			{Role: "tool", Name: "get_weather", ToolCallID: "call_1", Content: json.RawMessage(`"晴 22°C"`)},
		},
	}
	body, err := BuildBody(req, "minimax_m4", BuildOptions{
		WorkMode: true,
		Flatten:  true,
		Tools:    []ToolDef{{Name: "get_weather", Description: "天气查询"}},
	})
	if err != nil {
		t.Fatalf("BuildBody failed: %v", err)
	}
	s := string(body)
	if !strings.Contains(s, "available_tools") || !strings.Contains(s, "get_weather") || !strings.Contains(s, "晴 22°C") {
		t.Fatalf("missing expected tool context in body: %s", s[:min(len(s), 600)])
	}
}

func TestToolStreamFilterRepairsInvalidJSONEscapesAndNewlines(t *testing.T) {
	tools := []ToolDef{{Name: "workspace_shell"}}

	// 1. 实测真实场景：grep 正则里包含非法 JSON 转义 \s
	raw1 := `<doubao_tool_call>{"name":"workspace_shell","arguments":{"command":"echo '=== count ==='; grep -c -E '^\s+--[a-z0-9-]+:' /var/www/doubao/index.html; echo DONE"}}</doubao_tool_call>`
	text1, calls1 := ExtractToolCalls(raw1, tools, "call_")
	if text1 != "" || len(calls1) != 1 || calls1[0].Name != "workspace_shell" {
		t.Fatalf("case1 failed: text=%q calls=%+v", text1, calls1)
	}
	var args1 map[string]string
	if err := json.Unmarshal(calls1[0].Arguments, &args1); err != nil {
		t.Fatalf("case1 invalid arguments json: %v (%s)", err, string(calls1[0].Arguments))
	}
	if !strings.Contains(args1["command"], `grep -c -E '^\s+--[a-z0-9-]+:'`) {
		t.Fatalf("case1 regex corrupted: %q", args1["command"])
	}

	// 2. 未转义的真实换行 + 尾随逗号 + \d/\w/\'/\$
	raw2 := "<doubao_tool_call>{\"name\":\"workspace_shell\",\"arguments\":{\"command\":\"cat > a.sh <<'EOF'\ngrep -E '\\d+\\w+' $HOME\nEOF\",},}</doubao_tool_call>"
	text2, calls2 := ExtractToolCalls(raw2, tools, "call_")
	if text2 != "" || len(calls2) != 1 {
		t.Fatalf("case2 failed: text=%q calls=%+v", text2, calls2)
	}
	var args2 map[string]string
	if err := json.Unmarshal(calls2[0].Arguments, &args2); err != nil || !strings.Contains(args2["command"], "\n") {
		t.Fatalf("case2 args=%+v err=%v", args2, err)
	}

	// 3. 连续两个 JSON 对象 + 缺失末尾花括号
	raw3 := `<doubao_tool_call>{"name":"workspace_shell","arguments":{"command":"ls -la"}}` + "\n" + `{"name":"workspace_shell","arguments":{"command":"pwd"}}</doubao_tool_call>`
	text3, calls3 := ExtractToolCalls(raw3, tools, "call_")
	if text3 != "" || len(calls3) != 2 {
		t.Fatalf("case3 multi-object failed: text=%q calls=%+v", text3, calls3)
	}
	raw4 := `<doubao_tool_call>{"name":"workspace_shell","arguments":{"command":"ls -la"}</doubao_tool_call>`
	text4, calls4 := ExtractToolCalls(raw4, tools, "call_")
	if text4 != "" || len(calls4) != 1 {
		t.Fatalf("case4 missing trailing brace failed: text=%q calls=%+v", text4, calls4)
	}

	// 4. 已正确转义的 \\s 绝不能被二次转义
	raw5 := `<doubao_tool_call>{"name":"workspace_shell","arguments":{"command":"grep '\\s+'"}}</doubao_tool_call>`
	text5, calls5 := ExtractToolCalls(raw5, tools, "call_")
	if text5 != "" || len(calls5) != 1 {
		t.Fatalf("case5 failed: text=%q calls=%+v", text5, calls5)
	}
	var args5 map[string]string
	_ = json.Unmarshal(calls5[0].Arguments, &args5)
	if args5["command"] != `grep '\s+'` {
		t.Fatalf("case5 double-escaped: got %q", args5["command"])
	}
}

// 回归：上游把整段工具 JSON 又转义一层（{\"name\":...}），arguments 里带非法转义 \ 与尾随逗号。
// 常规 repairToolJSON 修不回来（\" 配对错位），此前 parsePayload 全链失败：
// 标签原文泄漏进正文、调用丢失。unescapeLayer 剥一层后应恢复 get_weather(city=上海)。
func TestToolStreamFilterUnwrapsDoubleEscapedBody(t *testing.T) {
	tools := []ToolDef{{Name: "get_weather"}}
	f := NewToolStreamFilter(tools, "call_")
	raw := `{\"name\":\"get_weather\",\"arguments\":{\"city\":\"上海\",\"path\":\"C:\\ temp\"},}`
	text := f.Feed("<doubao_tool_call>" + raw + "</doubao_tool_call>")
	rem, calls := f.Flush()
	text += rem
	if strings.TrimSpace(text) != "" {
		t.Fatalf("expected no leaked text, got %q", text)
	}
	if len(calls) != 1 || calls[0].Name != "get_weather" {
		t.Fatalf("expected 1 get_weather call, got %+v", calls)
	}
	var args struct {
		City string `json:"city"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil {
		t.Fatalf("arguments not valid json: %v (%s)", err, string(calls[0].Arguments))
	}
	if args.City != "上海" || args.Path != "C:\\ temp" {
		t.Fatalf("unexpected args: %+v", args)
	}
}

func TestToolStreamFilterDoubleEscapedMultilineAndQuoted(t *testing.T) {
	tools := []ToolDef{{Name: "get_weather"}}

	// 1. 双重转义多行 JSON（字符串外含 \n，字符串内含 \\n 与 \\\"）
	raw1 := `{\n  \"name\": \"get_weather\",\n  \"arguments\": {\"city\": \"上海\", \"note\": \"line1\\nline2\", \"quote\": \"say \\\"hi\\\"\"}\n}`
	text1, calls1 := ExtractToolCalls("<doubao_tool_call>"+raw1+"</doubao_tool_call>", tools, "call_")
	if strings.TrimSpace(text1) != "" {
		t.Fatalf("case1 expected no leaked text, got %q", text1)
	}
	if len(calls1) != 1 || calls1[0].Name != "get_weather" {
		t.Fatalf("case1 expected 1 get_weather call, got %+v", calls1)
	}
	var args1 struct {
		City  string `json:"city"`
		Note  string `json:"note"`
		Quote string `json:"quote"`
	}
	if err := json.Unmarshal(calls1[0].Arguments, &args1); err != nil {
		t.Fatalf("case1 arguments not valid json: %v (%s)", err, string(calls1[0].Arguments))
	}
	if args1.City != "上海" || args1.Note != "line1\nline2" || args1.Quote != `say "hi"` {
		t.Fatalf("case1 unexpected args: %+v", args1)
	}

	// 2. 外层双引号包裹的双重转义 JSON（带非法转义 \ 与尾随逗号）
	raw2 := `"{\"name\":\"get_weather\",\"arguments\":{\"city\":\"北京\",\"path\":\"C:\\ temp\"},}"`
	text2, calls2 := ExtractToolCalls("<doubao_tool_call>"+raw2+"</doubao_tool_call>", tools, "call_")
	if strings.TrimSpace(text2) != "" {
		t.Fatalf("case2 expected no leaked text, got %q", text2)
	}
	if len(calls2) != 1 || calls2[0].Name != "get_weather" {
		t.Fatalf("case2 expected 1 get_weather call, got %+v", calls2)
	}
	var args2 struct {
		City string `json:"city"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(calls2[0].Arguments, &args2); err != nil {
		t.Fatalf("case2 arguments not valid json: %v (%s)", err, string(calls2[0].Arguments))
	}
	if args2.City != "北京" || args2.Path != "C:\\ temp" {
		t.Fatalf("case2 unexpected args: %+v", args2)
	}
}

func TestToolStreamFilterRegularEnvelopeAndBraceBeforeUnescape(t *testing.T) {
	tools := []ToolDef{{Name: "read"}}
	want := `C:\Users\test\file.txt`

	// 1. 常规有效 JSON 带杂散前缀文字：应先走 extractJSONEnvelope，绝不能被 unescapeLayer 误剥 \\t / \\f
	raw1 := `Calling tool: {"name":"read","arguments":{"path":"C:\\Users\\test\\file.txt"}}`
	text1, calls1 := ExtractToolCalls("<doubao_tool_call>"+raw1+"</doubao_tool_call>", tools, "call_")
	if strings.TrimSpace(text1) != "" {
		t.Fatalf("case1 expected no leaked text, got %q", text1)
	}
	if len(calls1) != 1 || calls1[0].Name != "read" {
		t.Fatalf("case1 expected 1 read call, got %+v", calls1)
	}
	var args1 struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(calls1[0].Arguments, &args1); err != nil {
		t.Fatalf("case1 arguments not valid json: %v (%s)", err, string(calls1[0].Arguments))
	}
	if args1.Path != want {
		t.Fatalf("case1 path corrupted: got %q, want %q", args1.Path, want)
	}

	// 2. 常规有效 JSON 缺少末尾 }：应先走 balanceTrailingBraces，绝不能被 unescapeLayer 误剥 \\t / \\f
	raw2 := `{"name":"read","arguments":{"path":"C:\\Users\\test\\file.txt"}`
	text2, calls2 := ExtractToolCalls("<doubao_tool_call>"+raw2+"</doubao_tool_call>", tools, "call_")
	if strings.TrimSpace(text2) != "" {
		t.Fatalf("case2 expected no leaked text, got %q", text2)
	}
	if len(calls2) != 1 || calls2[0].Name != "read" {
		t.Fatalf("case2 expected 1 read call, got %+v", calls2)
	}
	var args2 struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(calls2[0].Arguments, &args2); err != nil {
		t.Fatalf("case2 arguments not valid json: %v (%s)", err, string(calls2[0].Arguments))
	}
	if args2.Path != want {
		t.Fatalf("case2 path corrupted: got %q, want %q", args2.Path, want)
	}
}

func TestToolStreamFilterIssue16TruncatedPayload(t *testing.T) {
	tools := []ToolDef{{Name: "web_search"}, {Name: "bash"}}

	// 样本 1：流在标签内结束，JSON 被截断（无闭合标签、无闭合引号/数组/对象）
	raw := "<doubao_tool_call>\n{\"name\": \"web_search\", \"arguments\": {\"queries\":[\"ColorOS 17.0.2 更新 值得吗 酷安\",\"真我 GT7 Pro ColorOS 17 升级 体验问题 论坛\",\"ColorOS 17 升级 耗电 卡顿 bug 避坑\",\"realme 17.0.2 更新 贴"
	f := NewToolStreamFilter(tools, "call_")
	var out strings.Builder
	for i := 0; i < len(raw); i += 17 {
		end := i + 17
		if end > len(raw) {
			end = len(raw)
		}
		out.WriteString(f.Feed(raw[i:end]))
	}
	rem, calls := f.Flush()
	out.WriteString(rem)
	if strings.Contains(out.String(), ToolCallOpenTag) {
		t.Fatalf("leaked open tag: %q", out.String())
	}
	if len(calls) != 1 || calls[0].Name != "web_search" {
		t.Fatalf("expected recovered web_search call, got %+v (dropped=%+v)", calls, f.Dropped())
	}
	var args struct {
		Queries []string `json:"queries"`
	}
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil {
		t.Fatalf("invalid arguments json: %v (%s)", err, string(calls[0].Arguments))
	}
	if len(args.Queries) != 4 || args.Queries[0] != "ColorOS 17.0.2 更新 值得吗 酷安" {
		t.Fatalf("unexpected queries: %+v", args.Queries)
	}

	// 变体：截断在悬空键中间、尾逗号后、以及单个反斜杠处
	variants := []struct {
		name string
		raw  string
		want string
	}{
		{"mid_key", `<doubao_tool_call>{"name":"bash","arguments":{"command":"ls","desc`, "ls"},
		{"after_colon", `<doubao_tool_call>{"name":"bash","arguments":{"command":"ls","desc":`, "ls"},
		{"trailing_comma", `<doubao_tool_call>{"name":"bash","arguments":{"command":"ls",`, "ls"},
		{"trailing_backslash", `<doubao_tool_call>{"name":"bash","arguments":{"command":"ls\`, "ls"},
	}
	for _, tc := range variants {
		text, cs, dropped := ExtractToolCallsDetailed(tc.raw, tools, "call_")
		if strings.Contains(text, ToolCallOpenTag) || len(dropped) != 0 {
			t.Fatalf("%s leaked/dropped: text=%q dropped=%+v", tc.name, text, dropped)
		}
		if len(cs) != 1 || cs[0].Name != "bash" {
			t.Fatalf("%s expected 1 bash call, got %+v", tc.name, cs)
		}
		var a struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(cs[0].Arguments, &a); err != nil || a.Command != tc.want {
			t.Fatalf("%s unexpected command: %+v err=%v", tc.name, a, err)
		}
	}
}

func TestToolStreamFilterIssue16UnescapedInnerQuotes(t *testing.T) {
	tools := []ToolDef{{Name: "bash"}}

	// 样本 2：字符串内英文双引号未转义
	raw := `<doubao_tool_call>{"name": "bash", "arguments": {"description": "递归列出各子目录内容并查看关键文件", "command": "for d in adcheck backupe wb2api wb2api-src workbuddy-web-tools; do echo "===== $d ====="; ls "/root/workspace/reorganize_layout_oneclick.py"; done", "sandbox_permissions": "danger-full-access"}}</doubao_tool_call>`
	text, calls, dropped := ExtractToolCallsDetailed(raw, tools, "call_")
	if text != "" || len(dropped) != 0 {
		t.Fatalf("unexpected text=%q dropped=%+v", text, dropped)
	}
	if len(calls) != 1 || calls[0].Name != "bash" {
		t.Fatalf("expected 1 bash call, got %+v", calls)
	}
	var args struct {
		Description        string `json:"description"`
		Command            string `json:"command"`
		SandboxPermissions string `json:"sandbox_permissions"`
	}
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil {
		t.Fatalf("invalid arguments json: %v (%s)", err, string(calls[0].Arguments))
	}
	if !strings.Contains(args.Command, `echo "===== $d ====="; ls "/root/workspace/reorganize_layout_oneclick.py"`) {
		t.Fatalf("command corrupted: %q", args.Command)
	}
	if args.SandboxPermissions != "danger-full-access" {
		t.Fatalf("sandbox_permissions lost: %q", args.SandboxPermissions)
	}

	// 变体：含 [ "$x" ]、awk '{print "hi"}'、python -c 'd = {"a": 1}'、grep "foo", bar
	variants := []struct {
		name string
		raw  string
		want string
	}{
		{"bracket", `<doubao_tool_call>{"name":"bash","arguments":{"command":"if [ "$x" ]; then echo ok; fi"}}</doubao_tool_call>`, `if [ "$x" ]; then echo ok; fi`},
		{"awk", `<doubao_tool_call>{"name":"bash","arguments":{"command":"awk '{print "hi"}' f"}}</doubao_tool_call>`, `awk '{print "hi"}' f`},
		{"python_dict", `<doubao_tool_call>{"name":"bash","arguments":{"command":"python -c 'd = {"a": 1}'"}}</doubao_tool_call>`, `python -c 'd = {"a": 1}'`},
		{"grep_comma", `<doubao_tool_call>{"name":"bash","arguments":{"command":"grep "foo", bar"}}</doubao_tool_call>`, `grep "foo", bar`},
	}
	for _, tc := range variants {
		tx, cs, dr := ExtractToolCallsDetailed(tc.raw, tools, "call_")
		if tx != "" || len(dr) != 0 || len(cs) != 1 {
			t.Fatalf("%s failed: text=%q dropped=%+v calls=%+v", tc.name, tx, dr, cs)
		}
		var a struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(cs[0].Arguments, &a); err != nil || a.Command != tc.want {
			t.Fatalf("%s got %q, want %q (err=%v)", tc.name, a.Command, tc.want, err)
		}
	}
}

func TestToolStreamFilterIssue16DanglingKeysAndArrays(t *testing.T) {
	tools := []ToolDef{{Name: "bash"}, {Name: "web_search"}}

	// 样本 3：对象末尾多一个没有值的悬空键 "能力"
	raw := `<doubao_tool_call>{"name": "bash", "arguments": {"description": "运行 hello 脚本验证本机执行", "command": "mkdir -p /root/workspace && printf '#!/usr/bin/env bash\\necho \"hello from $(whoami) @ $(pwd)\"\\n' > /root/workspace/hello.sh && chmod +x /root/workspace/hello.sh && /root/workspace/hello.sh", "能力"}}</doubao_tool_call>`
	text, calls, dropped := ExtractToolCallsDetailed(raw, tools, "call_")
	if text != "" || len(dropped) != 0 {
		t.Fatalf("unexpected text=%q dropped=%+v", text, dropped)
	}
	if len(calls) != 1 || calls[0].Name != "bash" {
		t.Fatalf("expected 1 bash call, got %+v", calls)
	}
	var args map[string]any
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil {
		t.Fatalf("invalid arguments json: %v (%s)", err, string(calls[0].Arguments))
	}
	if _, has := args["能力"]; has {
		t.Fatalf("dangling key should be stripped: %+v", args)
	}
	if _, has := args["command"]; !has {
		t.Fatalf("missing command: %+v", args)
	}

	// 变体：多个悬空键、带冒号无值、开头悬空键
	variants := []string{
		`<doubao_tool_call>{"name":"bash","arguments":{"command":"ls","a","b"}}</doubao_tool_call>`,
		`<doubao_tool_call>{"name":"bash","arguments":{"command":"ls","x":}}</doubao_tool_call>`,
		`<doubao_tool_call>{"name":"bash","arguments":{"x","command":"ls"}}</doubao_tool_call>`,
	}
	for i, v := range variants {
		tx, cs, dr := ExtractToolCallsDetailed(v, tools, "call_")
		if tx != "" || len(dr) != 0 || len(cs) != 1 {
			t.Fatalf("variant %d failed: text=%q dropped=%+v calls=%+v", i, tx, dr, cs)
		}
		var a map[string]string
		if err := json.Unmarshal(cs[0].Arguments, &a); err != nil || a["command"] != "ls" {
			t.Fatalf("variant %d args=%+v err=%v", i, a, err)
		}
	}

	// 数组元素绝不能被误删
	arrRaw := `<doubao_tool_call>{"name":"web_search","arguments":{"queries":["a","b","c"]}}</doubao_tool_call>`
	_, arrCalls, arrDrop := ExtractToolCallsDetailed(arrRaw, tools, "call_")
	if len(arrDrop) != 0 || len(arrCalls) != 1 {
		t.Fatalf("array call failed: calls=%+v dropped=%+v", arrCalls, arrDrop)
	}
	var qArgs struct {
		Queries []string `json:"queries"`
	}
	if err := json.Unmarshal(arrCalls[0].Arguments, &qArgs); err != nil || len(qArgs.Queries) != 3 {
		t.Fatalf("array elements corrupted: %+v err=%v", qArgs, err)
	}
}

func TestToolStreamFilterDropsUnrecoverableWithoutLeak(t *testing.T) {
	tools := []ToolDef{{Name: "bash"}}

	// 1. 完全不可修复的闭合标签
	tx1, cs1, dr1 := ExtractToolCallsDetailed("<doubao_tool_call>{not json at all}</doubao_tool_call>", tools, "call_")
	if tx1 != "" || len(cs1) != 0 || len(dr1) != 1 {
		t.Fatalf("case1 unexpected: text=%q calls=%+v dropped=%+v", tx1, cs1, dr1)
	}
	if strings.Contains(tx1, ToolCallOpenTag) || strings.Contains(tx1, ToolCallCloseTag) {
		t.Fatalf("case1 leaked xml tags: %q", tx1)
	}

	// 2. 完全不可修复的未闭合标签
	tx2, cs2, dr2 := ExtractToolCallsDetailed("<doubao_tool_call>{broken", tools, "call_")
	if tx2 != "" || len(cs2) != 0 || len(dr2) != 1 {
		t.Fatalf("case2 unexpected: text=%q calls=%+v dropped=%+v", tx2, cs2, dr2)
	}

	// 3. 混合：正常文本 + 合法调用 + 不可修复调用
	mixed := "先执行一步。<doubao_tool_call>{\"name\":\"bash\",\"arguments\":{\"command\":\"pwd\"}}</doubao_tool_call>中间。<doubao_tool_call>{garbage}</doubao_tool_call>结束。"
	tx3, cs3, dr3 := ExtractToolCallsDetailed(mixed, tools, "call_")
	if strings.Contains(tx3, ToolCallOpenTag) || strings.Contains(tx3, "{garbage}") {
		t.Fatalf("case3 leaked raw tag/body: %q", tx3)
	}
	if !strings.Contains(tx3, "先执行一步。") || !strings.Contains(tx3, "中间。") || !strings.Contains(tx3, "结束。") {
		t.Fatalf("case3 lost normal text: %q", tx3)
	}
	if len(cs3) != 1 || cs3[0].Name != "bash" || len(dr3) != 1 {
		t.Fatalf("case3 unexpected calls/dropped: calls=%+v dropped=%+v", cs3, dr3)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

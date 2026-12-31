package doubao

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	ToolCallOpenTag         = "<doubao_tool_call>"
	ToolCallCloseTag        = "</doubao_tool_call>"
	MalformedToolCallNotice = "[工具调用解析失败：模型输出的工具调用参数格式异常，请重试]"
)

// ToolDef 统一工具定义（兼容 OpenAI Chat / OpenAI Responses / Anthropic / MCP 工具）。
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// OpenAITool OpenAI /v1/chat/completions 请求中的 tools 项。
type OpenAITool struct {
	Type     string `json:"type"`
	Function *struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function,omitempty"`
	// 兼容平铺格式（Responses 风格）
	Name        string          `json:"name,omitempty"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// OpenAIToolCall OpenAI assistant 消息中的 tool_calls 项。
type OpenAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ParsedToolCall 从模型输出中拦截解析出的工具调用。
type ParsedToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ConvertOpenAITools 把 OpenAI tools 列表归一化为 ToolDef 列表。
func ConvertOpenAITools(in []OpenAITool) []ToolDef {
	if len(in) == 0 {
		return nil
	}
	out := make([]ToolDef, 0, len(in))
	for _, t := range in {
		if t.Function != nil && strings.TrimSpace(t.Function.Name) != "" {
			out = append(out, ToolDef{
				Name:        strings.TrimSpace(t.Function.Name),
				Description: strings.TrimSpace(t.Function.Description),
				Parameters:  t.Function.Parameters,
			})
		} else if strings.TrimSpace(t.Name) != "" {
			out = append(out, ToolDef{
				Name:        strings.TrimSpace(t.Name),
				Description: strings.TrimSpace(t.Description),
				Parameters:  t.Parameters,
			})
		}
	}
	return out
}

// ParseToolChoice 规范化 OpenAI / Anthropic 的 tool_choice：返回 ("auto"|"none"|"required"|"tool:<name>")。
func ParseToolChoice(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "auto"
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		s = strings.ToLower(strings.TrimSpace(s))
		switch s {
		case "none", "required", "auto":
			return s
		case "any":
			return "required"
		default:
			if s != "" {
				return s
			}
			return "auto"
		}
	}
	var obj struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		switch strings.ToLower(strings.TrimSpace(obj.Type)) {
		case "none":
			return "none"
		case "any", "required":
			return "required"
		case "tool", "function":
			n := strings.TrimSpace(obj.Name)
			if n == "" && obj.Function != nil {
				n = strings.TrimSpace(obj.Function.Name)
			}
			if n != "" {
				return "tool:" + n
			}
			return "required"
		}
	}
	return "auto"
}

func compactSchema(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) == nil && buf.Len() > 0 {
		s := buf.String()
		if len([]rune(s)) > 1600 {
			r := []rune(s)
			return string(r[:1600]) + "..."
		}
		return s
	}
	return "{}"
}

func trimRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

// BuildToolPrompt 构造客户端工具/MCP 调用协议提示词（替代普通无工具约束）。
func BuildToolPrompt(tools []ToolDef, toolChoice string) string {
	if len(tools) == 0 || toolChoice == "none" {
		return ""
	}
	var b strings.Builder
	b.WriteString("[API工具调用协议]\n")
	b.WriteString("1. 严禁调用豆包内置的本地/云端工具、技能文档（skill）、文件读写、终端命令或沙箱环境。\n")
	b.WriteString("2. 你可以调用下方 <available_tools> 中由外部客户端（含本地工具与 MCP 工具）提供的工具。\n")
	b.WriteString("3. 当需要调用工具时，必须且只能按如下精确 XML 格式输出（可连续输出多个以并行调用），输出完工具调用块后请立刻结束本轮回复，不要编造工具返回结果：\n")
	b.WriteString(ToolCallOpenTag + "\n")
	b.WriteString(`{"name": "工具名", "arguments": {"参数名": "参数值"}}` + "\n")
	b.WriteString(ToolCallCloseTag + "\n")
	b.WriteString("4. arguments 必须是合法 JSON 对象（字符串内双引号请转义为 \\\"，反斜杠如 \\\\s、\\\\d、\\\\n 请双写转义），工具名必须与 <available_tools> 完全一致（保留所有下划线如 __），不要在标签外重复输出 JSON；若不需要调用工具，请直接用纯文本回答，不要输出 " + ToolCallOpenTag + " 标签。\n")

	if toolChoice == "required" {
		b.WriteString("5. 【强制要求】本轮必须至少调用一个 <available_tools> 中的工具。\n")
	} else if strings.HasPrefix(toolChoice, "tool:") {
		target := strings.TrimPrefix(toolChoice, "tool:")
		b.WriteString(fmt.Sprintf("5. 【强制要求】本轮必须调用工具 %q。\n", target))
	}

	b.WriteString("\n<available_tools>\n")
	for _, t := range tools {
		b.WriteString("- name: " + t.Name + "\n")
		if d := trimRunes(t.Description, 360); d != "" {
			b.WriteString("  description: " + strings.ReplaceAll(d, "\n", " ") + "\n")
		}
		b.WriteString("  parameters: " + compactSchema(t.Parameters) + "\n")
	}
	b.WriteString("</available_tools>\n\n")
	return b.String()
}

// ToolStreamFilter 流式拦截 <doubao_tool_call>...</doubao_tool_call>，
// 普通文本零延迟透传，仅在疑似标签边界或标签内部缓冲。
type ToolStreamFilter struct {
	allowed  map[string]bool
	idPrefix string
	inTag    bool
	pending  string
	calls    []ParsedToolCall
	dropped  []string
	seq      int
}

// Dropped 返回本轮流中被识别为 <doubao_tool_call> 但修复后仍无法解析的原始载荷副本。
func (f *ToolStreamFilter) Dropped() []string {
	if len(f.dropped) == 0 {
		return nil
	}
	return append([]string(nil), f.dropped...)
}

// NewToolStreamFilter 构造流式工具调用过滤器。
func NewToolStreamFilter(tools []ToolDef, idPrefix string) *ToolStreamFilter {
	allowed := make(map[string]bool, len(tools))
	for _, t := range tools {
		if t.Name != "" {
			allowed[t.Name] = true
		}
	}
	if idPrefix == "" {
		idPrefix = "call_"
	}
	return &ToolStreamFilter{
		allowed:  allowed,
		idPrefix: idPrefix,
	}
}

func (f *ToolStreamFilter) nextID() string {
	f.seq++
	return fmt.Sprintf("%s%s_%d", f.idPrefix, strings.ReplaceAll(uuid()[:12], "-", ""), f.seq)
}

// Feed 喂入一段增量文本，返回可安全立即下发给客户端的普通文本。
func (f *ToolStreamFilter) Feed(chunk string) string {
	if chunk == "" {
		return ""
	}
	f.pending += chunk
	var out strings.Builder

	for {
		if !f.inTag {
			idx := strings.Index(f.pending, ToolCallOpenTag)
			if idx >= 0 {
				out.WriteString(f.pending[:idx])
				f.pending = f.pending[idx+len(ToolCallOpenTag):]
				f.inTag = true
				continue
			}
			// 检查尾部是否可能是 <doubao_tool_call> 的前缀
			keep := partialPrefixLen(f.pending, ToolCallOpenTag)
			if keep < len(f.pending) {
				out.WriteString(f.pending[:len(f.pending)-keep])
				f.pending = f.pending[len(f.pending)-keep:]
			}
			break
		}
		// inTag == true：寻找结束标签
		endIdx := strings.Index(f.pending, ToolCallCloseTag)
		if endIdx < 0 {
			break
		}
		rawBody := f.pending[:endIdx]
		f.pending = f.pending[endIdx+len(ToolCallCloseTag):]
		f.inTag = false
		parsed := f.parsePayload(rawBody)
		if len(parsed) > 0 {
			f.calls = append(f.calls, parsed...)
		} else {
			// 解析仍失败时不再把 <doubao_tool_call> 原文泄漏进正文，记录供上层日志与安全提示处理
			if trimmed := strings.TrimSpace(rawBody); trimmed != "" {
				f.dropped = append(f.dropped, trimmed)
			}
		}
	}
	return out.String()
}

// Flush 流结束时刷新残留缓冲并返回所有拦截到的工具调用。
func (f *ToolStreamFilter) Flush() (string, []ParsedToolCall) {
	rem := ""
	if f.inTag {
		if parsed := f.parsePayload(f.pending); len(parsed) > 0 {
			f.calls = append(f.calls, parsed...)
		} else if parsed := f.parseTruncatedPayload(f.pending); len(parsed) > 0 {
			f.calls = append(f.calls, parsed...)
		} else if trimmed := strings.TrimSpace(f.pending); trimmed != "" {
			f.dropped = append(f.dropped, trimmed)
		}
	} else {
		rem = f.pending
	}
	f.pending = ""
	f.inTag = false
	return rem, f.calls
}

// ExtractToolCallsDetailed 非流式一次性提取普通文本、工具调用列表及解析失败被丢弃的载荷。
func ExtractToolCallsDetailed(full string, tools []ToolDef, idPrefix string) (string, []ParsedToolCall, []string) {
	f := NewToolStreamFilter(tools, idPrefix)
	s1 := f.Feed(full)
	s2, calls := f.Flush()
	return strings.TrimSpace(s1 + s2), calls, f.Dropped()
}

// ExtractToolCalls 非流式一次性提取普通文本与工具调用列表。
func ExtractToolCalls(full string, tools []ToolDef, idPrefix string) (string, []ParsedToolCall) {
	text, calls, _ := ExtractToolCallsDetailed(full, tools, idPrefix)
	return text, calls
}

func partialPrefixLen(s, tag string) int {
	max := len(tag) - 1
	if len(s) < max {
		max = len(s)
	}
	for n := max; n >= 1; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

func stripCodeFence(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	return s
}

func (f *ToolStreamFilter) parsePayload(raw string) []ParsedToolCall {
	s := stripCodeFence(raw)
	if s == "" {
		return nil
	}

	// 容错：上一个调用漏写闭合标签导致标签内包含多个连续 <doubao_tool_call>
	if strings.Contains(s, ToolCallOpenTag) {
		parts := strings.Split(s, ToolCallOpenTag)
		var combined []ParsedToolCall
		for _, part := range parts {
			seg := strings.TrimSpace(strings.ReplaceAll(part, ToolCallCloseTag, ""))
			if seg == "" {
				continue
			}
			if calls := f.parsePayload(seg); len(calls) > 0 {
				combined = append(combined, calls...)
			}
		}
		if len(combined) > 0 {
			return combined
		}
	}

	if calls := f.parseCandidate(s); len(calls) > 0 {
		return calls
	}
	// 双重转义兜底：上游把整段工具 JSON 又做了一层文本转义（典型：传输层加倍反斜杠，
	// 出现 {\"name\":... 这种包裹或外包双引号），repairToolJSON 修不回来。剥一层转义后再走修复链。
	// 严格放在常规修复链（含 extractJSONEnvelope / balanceTrailingBraces / escapeInnerQuotes）全部失败之后，
	// 避免误伤带前后杂散文字或缺失末尾括号的正常转义路径。
	rawInner := s
	if len(rawInner) >= 2 && rawInner[0] == '"' && rawInner[len(rawInner)-1] == '"' {
		rawInner = rawInner[1 : len(rawInner)-1]
	}
	if stripped := unescapeLayer(rawInner); stripped != s {
		if calls := f.parseCandidate(stripped); len(calls) > 0 {
			return calls
		}
	}
	return nil
}

func (f *ToolStreamFilter) parseTruncatedPayload(raw string) []ParsedToolCall {
	s := stripCodeFence(raw)
	if s == "" {
		return nil
	}
	variants := []string{s, repairToolJSON(s), escapeInnerQuotes(s)}
	if strings.ContainsRune(s, '\\') {
		rawInner := s
		if len(rawInner) >= 2 && rawInner[0] == '"' {
			rawInner = rawInner[1:]
			if strings.HasSuffix(rawInner, `"`) {
				rawInner = rawInner[:len(rawInner)-1]
			}
		}
		if stripped := unescapeLayer(rawInner); stripped != s {
			variants = append(variants, stripped)
		}
	}
	seen := make(map[string]bool, len(variants))
	for _, v := range variants {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		comp := completeTruncatedJSON(v)
		if comp == "" {
			continue
		}
		if calls := f.parseCandidate(comp); len(calls) > 0 {
			return calls
		}
	}
	return nil
}

func (f *ToolStreamFilter) parseCandidate(s string) []ParsedToolCall {
	if calls := f.parseSingleVariant(s); len(calls) > 0 {
		return calls
	}
	if escaped := escapeInnerQuotes(s); escaped != s {
		if calls := f.parseSingleVariant(escaped); len(calls) > 0 {
			return calls
		}
	}
	if sub := extractJSONEnvelope(s); sub != "" && sub != s {
		if escaped := escapeInnerQuotes(sub); escaped != sub {
			if calls := f.parseSingleVariant(escaped); len(calls) > 0 {
				return calls
			}
		}
	}
	return nil
}

func (f *ToolStreamFilter) parseSingleVariant(s string) []ParsedToolCall {
	if calls := f.parseCallJSON(s); len(calls) > 0 {
		return calls
	}
	// 容错修复：模型在 shell/正则命令里常漏转义 \s、\d、\w、\'、\$、真实换行或尾随逗号
	repaired := repairToolJSON(s)
	if calls := f.parseCallJSON(repaired); len(calls) > 0 {
		return calls
	}
	// 容错剥离：移除对象末尾或中间没有值的悬空键（如 , "能力"} 或 , "x": }）
	base := stripDanglingKeys(repaired)
	if base != repaired {
		if calls := f.parseCallJSON(base); len(calls) > 0 {
			return calls
		}
	}
	// 容错截取：剥离标签内偶发的前后杂散文字，并尝试补全缺失的末尾闭合括号
	if sub := extractJSONEnvelope(base); sub != "" && sub != base {
		if calls := f.parseCallJSON(sub); len(calls) > 0 {
			return calls
		}
		if sub2 := stripDanglingKeys(sub); sub2 != sub {
			if calls := f.parseCallJSON(sub2); len(calls) > 0 {
				return calls
			}
			sub = sub2
		}
		if balanced := balanceTrailingBraces(sub); balanced != sub {
			if calls := f.parseCallJSON(balanced); len(calls) > 0 {
				return calls
			}
			if bal2 := stripDanglingKeys(balanced); bal2 != balanced {
				if calls := f.parseCallJSON(bal2); len(calls) > 0 {
					return calls
				}
			}
		}
	}
	if balanced := balanceTrailingBraces(base); balanced != base {
		if calls := f.parseCallJSON(balanced); len(calls) > 0 {
			return calls
		}
		if bal2 := stripDanglingKeys(balanced); bal2 != balanced {
			if calls := f.parseCallJSON(bal2); len(calls) > 0 {
				return calls
			}
		}
	}
	return nil
}

func (f *ToolStreamFilter) parseCallJSON(s string) []ParsedToolCall {
	var single rawCallObj
	if json.Unmarshal([]byte(s), &single) == nil && strings.TrimSpace(single.Name) != "" {
		if c, ok := f.normalizeCall(single); ok {
			return []ParsedToolCall{c}
		}
		return nil
	}

	var multi []rawCallObj
	if json.Unmarshal([]byte(s), &multi) == nil && len(multi) > 0 {
		out := make([]ParsedToolCall, 0, len(multi))
		for _, item := range multi {
			if c, ok := f.normalizeCall(item); ok {
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	// 兼容连续拼接多个 JSON 对象：{...}\n{...}
	dec := json.NewDecoder(strings.NewReader(s))
	var out []ParsedToolCall
	for {
		var item rawCallObj
		if err := dec.Decode(&item); err != nil {
			break
		}
		if c, ok := f.normalizeCall(item); ok {
			out = append(out, c)
		}
	}
	if len(out) > 0 {
		return out
	}
	return nil
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// repairToolJSON 修复模型在工具调用 JSON 中常见的轻微语法错误：
// 1. 字符串内非法转义（如正则/Shell 里的 \s、\d、\w、\.、\+、\'、\$、\1、非 4 位十六进制 \u 等）自动补为 \\X；
// 2. 字符串内未转义的真实换行/回车/制表符及控制字符自动转为 \n/\r/\t/\u00XX；
// 3. 对象/数组末尾多余的尾随逗号自动剔除。
func repairToolJSON(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	inStr := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !inStr {
			if ch == '"' {
				inStr = true
				b.WriteByte(ch)
				continue
			}
			if ch == ',' {
				j := i + 1
				for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n') {
					j++
				}
				if j < len(s) && (s[j] == '}' || s[j] == ']') {
					continue
				}
			}
			b.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inStr = false
			b.WriteByte(ch)
			continue
		}
		if ch == '\\' {
			if i+1 >= len(s) {
				b.WriteString(`\\`)
				continue
			}
			next := s[i+1]
			switch next {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				b.WriteByte('\\')
				b.WriteByte(next)
				i++
			case 'u':
				if i+5 < len(s) && isHex4(s[i+2:i+6]) {
					b.WriteString(s[i : i+6])
					i += 5
				} else {
					b.WriteString(`\\u`)
					i++
				}
			default:
				// 只把非法单反斜杠补成双反斜杠，不吞掉 next，让下一次循环按正常规则转义控制字符（如 \n/\r/\t）
				b.WriteString(`\\`)
			}
			continue
		}
		switch ch {
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if ch < 0x20 {
				b.WriteString(fmt.Sprintf(`\u%04x`, ch))
			} else {
				b.WriteByte(ch)
			}
		}
	}
	return b.String()
}

// unescapeLayer 剥掉一层文本转义包裹（\" → "、\\ → \、\n/\r/\t → 真实空白），
// 用于处理上游把整段工具 JSON 加倍转义的情况（如 {\"name\":...} 或 {\n  \"name\":...}）。
// 只在常规解析链全部失败后作为最后兜底调用，避免误伤已能解析的调用。
func unescapeLayer(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '"', '\\':
				b.WriteByte(s[i+1])
				i++
				continue
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func extractJSONEnvelope(s string) string {
	start := strings.IndexAny(s, "{[")
	if start < 0 {
		return ""
	}
	end := strings.LastIndexAny(s, "}]")
	if end <= start {
		return ""
	}
	return strings.TrimSpace(s[start : end+1])
}

func isJSONWS(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func nextNonWS(s string, i int) int {
	for i < len(s) && isJSONWS(s[i]) {
		i++
	}
	return i
}

// scanJSONString 从开引号 s[start]=='"' 扫描到对应的闭合引号，返回闭合引号后的索引与是否成功闭合。
func scanJSONString(s string, start int) (int, bool) {
	if start >= len(s) || s[start] != '"' {
		return start, false
	}
	esc := false
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		if esc {
			esc = false
			continue
		}
		if c == '\\' {
			esc = true
			continue
		}
		if c == '"' {
			return i + 1, true
		}
	}
	return len(s), false
}

// escapeInnerQuotes 结合 JSON 容器栈上下文，把字符串值内部未转义的英文双引号转义为 \"。
func escapeInnerQuotes(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	var stack []byte
	inStr := false
	esc := false
	expectKey := false
	curIsKey := false
	changed := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !inStr {
			b.WriteByte(ch)
			switch ch {
			case '{':
				stack = append(stack, '{')
				expectKey = true
			case '[':
				stack = append(stack, '[')
				expectKey = false
			case '}', ']':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				expectKey = false
			case ':':
				expectKey = false
			case ',':
				if len(stack) > 0 && stack[len(stack)-1] == '{' {
					expectKey = true
				} else {
					expectKey = false
				}
			case '"':
				inStr = true
				esc = false
				curIsKey = expectKey
			}
			continue
		}

		if esc {
			b.WriteByte(ch)
			esc = false
			continue
		}
		if ch == '\\' {
			b.WriteByte(ch)
			esc = true
			continue
		}
		if ch != '"' {
			b.WriteByte(ch)
			continue
		}

		top := byte(0)
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		isClose := false
		j := nextNonWS(s, i+1)
		if j >= len(s) {
			isClose = true
		} else {
			next := s[j]
			switch next {
			case ':':
				isClose = curIsKey || top == 0
			case ',':
				k := nextNonWS(s, j+1)
				switch top {
				case '{':
					if k >= len(s) || s[k] == '}' {
						isClose = true
					} else if s[k] == '"' {
						end, closed := scanJSONString(s, k)
						if !closed {
							isClose = true
						} else {
							m := nextNonWS(s, end)
							if m < len(s) && (s[m] == ':' || s[m] == '}') {
								isClose = true
							}
						}
					}
				case '[':
					if k >= len(s) {
						isClose = true
					} else {
						c := s[k]
						if c == '"' || c == '{' || c == '[' || c == '-' || (c >= '0' && c <= '9') || c == 't' || c == 'f' || c == 'n' || c == ']' {
							isClose = true
						}
					}
				case 0:
					isClose = true
				}
			case '}':
				if top == '{' || top == 0 {
					k := nextNonWS(s, j+1)
					if k >= len(s) || s[k] == ',' || s[k] == '}' || s[k] == ']' || s[k] == '{' {
						isClose = true
					}
				}
			case ']':
				if top == '[' || top == 0 {
					k := nextNonWS(s, j+1)
					if k >= len(s) || s[k] == ',' || s[k] == '}' || s[k] == ']' || s[k] == '{' {
						isClose = true
					}
				}
			}
		}

		if isClose {
			b.WriteByte('"')
			inStr = false
			curIsKey = false
		} else {
			b.WriteString(`\"`)
			changed = true
		}
	}
	if !changed {
		return s
	}
	return b.String()
}

// stripDanglingKeys 移除 JSON 对象中无值的悬空键（如 , "能力"}、{"能力"}、, "x": }），
// 绝不修改字符串字面量内部或数组 [...] 元素。
func stripDanglingKeys(s string) string {
	type frame struct {
		kind       byte
		expectKey  bool
		wroteEntry bool
		sawComma   bool
	}
	var b strings.Builder
	b.Grow(len(s))
	var stack []frame
	changed := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if len(stack) == 0 || stack[len(stack)-1].kind != '{' {
			if ch == '"' {
				end, _ := scanJSONString(s, i)
				b.WriteString(s[i:end])
				i = end - 1
				continue
			}
			b.WriteByte(ch)
			switch ch {
			case '{':
				stack = append(stack, frame{kind: '{', expectKey: true})
			case '[':
				stack = append(stack, frame{kind: '['})
			case '}', ']':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
			continue
		}

		top := &stack[len(stack)-1]
		if top.expectKey {
			if isJSONWS(ch) {
				b.WriteByte(ch)
				continue
			}
			if ch == ',' {
				changed = true
				top.sawComma = top.wroteEntry
				continue
			}
			if ch == '}' {
				if top.sawComma {
					changed = true
					top.sawComma = false
				}
				b.WriteByte('}')
				stack = stack[:len(stack)-1]
				continue
			}
			if ch == '"' {
				end, closed := scanJSONString(s, i)
				if !closed {
					if top.sawComma {
						b.WriteByte(',')
						top.sawComma = false
					}
					b.WriteString(s[i:end])
					i = end - 1
					continue
				}
				j := nextNonWS(s, end)
				if j < len(s) && s[j] == ':' {
					k := nextNonWS(s, j+1)
					if k >= len(s) || s[k] == '}' || s[k] == ',' {
						// 键后带冒号但缺少值（如 , "b": } 或 , "b": ,）
						changed = true
						if k < len(s) && s[k] == ',' {
							top.sawComma = top.wroteEntry
							i = k
						} else {
							i = k - 1
						}
						continue
					}
					if top.sawComma {
						b.WriteByte(',')
						top.sawComma = false
					}
					b.WriteString(s[i : j+1])
					top.wroteEntry = true
					top.expectKey = false
					i = j
					continue
				}
				if j >= len(s) || s[j] == ',' || s[j] == '}' {
					// 悬空键：只有字符串没有冒号和值（如 , "能力"}）
					changed = true
					if j < len(s) && s[j] == ',' {
						top.sawComma = top.wroteEntry
						i = j
					} else {
						i = j - 1
					}
					continue
				}
				if top.sawComma {
					b.WriteByte(',')
					top.sawComma = false
				}
				b.WriteString(s[i:end])
				top.wroteEntry = true
				top.expectKey = false
				i = end - 1
				continue
			}
			if top.sawComma {
				b.WriteByte(',')
				top.sawComma = false
			}
			b.WriteByte(ch)
			top.expectKey = false
			continue
		}

		// 对象值位置
		if ch == '"' {
			end, _ := scanJSONString(s, i)
			b.WriteString(s[i:end])
			i = end - 1
			continue
		}
		switch ch {
		case '{':
			b.WriteByte('{')
			stack = append(stack, frame{kind: '{', expectKey: true})
		case '[':
			b.WriteByte('[')
			stack = append(stack, frame{kind: '['})
		case ',':
			top.sawComma = top.wroteEntry
			top.expectKey = true
		case '}':
			if top.sawComma {
				changed = true
				top.sawComma = false
			}
			b.WriteByte('}')
			stack = stack[:len(stack)-1]
		default:
			b.WriteByte(ch)
		}
	}
	if !changed {
		return s
	}
	return b.String()
}

// completeTruncatedJSON 补全流式截断导致的未闭合字符串、数组、对象与尾逗号/悬空键。
func completeTruncatedJSON(s string) string {
	s = strings.TrimSpace(s)
	start := strings.IndexAny(s, "{[")
	if start < 0 {
		return ""
	}
	s = s[start:]

	inStr, esc := false, false
	var stack []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) > 0 && stack[len(stack)-1] == c {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if !inStr && len(stack) == 0 {
		return s
	}
	if len(stack) > 16 {
		return s
	}

	var b strings.Builder
	b.Grow(len(s) + len(stack) + 2)
	if inStr {
		if esc && len(s) > 0 {
			s = s[:len(s)-1]
		}
		b.WriteString(s)
		b.WriteByte('"')
	} else {
		trimmed := strings.TrimRight(s, " \t\r\n")
		for strings.HasSuffix(trimmed, ",") {
			trimmed = strings.TrimRight(trimmed[:len(trimmed)-1], " \t\r\n")
		}
		b.WriteString(trimmed)
	}
	for i := len(stack) - 1; i >= 0; i-- {
		b.WriteByte(stack[i])
	}
	return repairToolJSON(stripDanglingKeys(b.String()))
}

func balanceTrailingBraces(s string) string {
	inStr, esc := false, false
	var stack []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) == 0 || stack[len(stack)-1] != c {
				return s
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !inStr && len(stack) > 0 && len(stack) <= 4 {
		var b strings.Builder
		b.Grow(len(s) + len(stack))
		b.WriteString(s)
		for i := len(stack) - 1; i >= 0; i-- {
			b.WriteByte(stack[i])
		}
		return b.String()
	}
	return s
}

type rawCallObj struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
}

func (f *ToolStreamFilter) normalizeCall(item rawCallObj) (ParsedToolCall, bool) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return ParsedToolCall{}, false
	}
	if len(f.allowed) > 0 && !f.allowed[name] {
		normKey := func(v string) string {
			v = strings.ToLower(strings.TrimSpace(v))
			v = strings.ReplaceAll(v, "_", " ")
			v = strings.ReplaceAll(v, "-", " ")
			return strings.Join(strings.Fields(v), " ")
		}
		want := normKey(name)
		matched := ""
		for cand := range f.allowed {
			if normKey(cand) == want {
				if matched != "" {
					matched = ""
					break
				}
				matched = cand
			}
		}
		if matched == "" {
			return ParsedToolCall{}, false
		}
		name = matched
	}
	argsRaw := item.Arguments
	if len(argsRaw) == 0 {
		argsRaw = item.Input
	}
	args := normalizeJSONArgs(argsRaw)
	return ParsedToolCall{
		ID:        f.nextID(),
		Name:      name,
		Arguments: args,
	}, true
}

func normalizeJSONArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	// 兼容 arguments 被模型写成转义字符串的情况: "{\"city\":\"Beijing\"}"
	var str string
	if json.Unmarshal(raw, &str) == nil {
		str = strings.TrimSpace(str)
		if str == "" {
			return json.RawMessage(`{}`)
		}
		var obj map[string]any
		candidates := []string{
			str,
			repairToolJSON(str),
			stripDanglingKeys(repairToolJSON(str)),
			stripDanglingKeys(repairToolJSON(escapeInnerQuotes(str))),
		}
		for _, cand := range candidates {
			if json.Unmarshal([]byte(cand), &obj) == nil {
				if obj == nil {
					return json.RawMessage(`{}`)
				}
				b, _ := json.Marshal(obj)
				return b
			}
		}
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if obj == nil {
			return json.RawMessage(`{}`)
		}
		b, _ := json.Marshal(obj)
		return b
	}
	return json.RawMessage(`{}`)
}

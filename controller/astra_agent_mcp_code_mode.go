package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

const (
	astraAgentMCPCodeModeTimeout     = 5 * time.Second
	astraAgentMCPCodeModeMaxOutput   = 32 * 1024
	astraAgentMCPCodeModeMaxToolCall = 8
)

func astraAgentMCPCodeModeCatalog() []map[string]any {
	astraAgentExtMu.RLock()
	entries := make([]astraAgentMCPCatalogEntry, 0, len(astraAgentMCPCatalog))
	for _, e := range astraAgentMCPCatalog {
		entries = append(entries, e)
	}
	astraAgentExtMu.RUnlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].LocalName < entries[j].LocalName })
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		item := map[string]any{
			"name":        e.LocalName,
			"server":      e.ServerName,
			"remote_name": e.RemoteName,
			"description": astraTruncate(e.Description, 240),
		}
		if spec, ok := astraAgentDynamicToolSpecByName(e.LocalName); ok && spec.Parameters != nil {
			item["parameters"] = spec.Parameters
		}
		out = append(out, item)
	}
	return out
}

func astraAgentMCPCodeModeClampOutput(s string) string {
	const marker = "\n...[输出已截断，上限 32KB]"
	if len(s) <= astraAgentMCPCodeModeMaxOutput {
		return s
	}
	limit := astraAgentMCPCodeModeMaxOutput - len(marker)
	if limit < 0 {
		limit = 0
	}
	cut := s[:limit]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + marker
}

func astraAgentMCPCodeModeFormatValue(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		if v != nil && goja.IsNull(v) {
			return "null"
		}
		return "undefined"
	}
	exported := v.Export()
	if s, ok := exported.(string); ok {
		return s
	}
	if b, err := json.Marshal(exported); err == nil {
		return string(b)
	}
	return v.String()
}

// astraAgentMCPCodeMode 在无文件/网络/require 的受限 goja 运行时里批量同步调用 MCP 工具。
func astraAgentMCPCodeMode(ctx context.Context, input string) (string, error) {
	code := ""
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", errors.New("mcp_code_mode 需要 code 参数")
	}
	if strings.HasPrefix(trimmed, "{") {
		var req struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal([]byte(trimmed), &req); err == nil {
			code = strings.TrimSpace(req.Code)
			if code == "" {
				return "", errors.New("mcp_code_mode 需要非空的 code 参数")
			}
		} else {
			code = trimmed
		}
	} else {
		code = trimmed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	prog, err := goja.Compile("mcp_code_mode.js", code, false)
	if err != nil {
		return "", fmt.Errorf("mcp_code_mode 语法错误：%v", err)
	}

	vm := goja.New()
	timeoutCtx, cancel := context.WithTimeout(ctx, astraAgentMCPCodeModeTimeout)
	defer cancel()
	stopInterrupt := context.AfterFunc(timeoutCtx, func() {
		vm.Interrupt(context.DeadlineExceeded)
	})
	defer stopInterrupt()

	var output strings.Builder
	outputTruncated := false
	appendOutput := func(s string) {
		if outputTruncated || s == "" {
			return
		}
		if output.Len()+len(s) > astraAgentMCPCodeModeMaxOutput+1024 {
			remain := astraAgentMCPCodeModeMaxOutput + 1024 - output.Len()
			if remain > 0 {
				output.WriteString(s[:remain])
			}
			outputTruncated = true
			return
		}
		output.WriteString(s)
	}
	makeLogger := func(prefix string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			parts := make([]string, 0, len(call.Arguments))
			for _, arg := range call.Arguments {
				parts = append(parts, astraAgentMCPCodeModeFormatValue(arg))
			}
			line := strings.Join(parts, " ")
			if prefix != "" {
				line = prefix + line
			}
			appendOutput(line + "\n")
			return goja.Undefined()
		}
	}
	consoleObj := vm.NewObject()
	_ = consoleObj.Set("log", makeLogger(""))
	_ = consoleObj.Set("info", makeLogger(""))
	_ = consoleObj.Set("warn", makeLogger("[warn] "))
	_ = consoleObj.Set("error", makeLogger("[error] "))
	if err := vm.Set("console", consoleObj); err != nil {
		return "", fmt.Errorf("mcp_code_mode 初始化 console 失败：%v", err)
	}

	callCount := 0
	listFn := func(goja.FunctionCall) goja.Value {
		return vm.ToValue(astraAgentMCPCodeModeCatalog())
	}
	callFn := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Argument(0)) || goja.IsNull(call.Argument(0)) {
			panic(vm.NewGoError(errors.New("tools.call 需要工具名称")))
		}
		name := strings.TrimSpace(call.Argument(0).String())
		if name == "" {
			panic(vm.NewGoError(errors.New("tools.call 需要工具名称")))
		}
		if strings.EqualFold(name, "mcp_code_mode") {
			panic(vm.NewGoError(errors.New("禁止在 mcp_code_mode 内嵌套调用 mcp_code_mode")))
		}
		localName := astraAgentMCPResolveName(name)
		if strings.EqualFold(localName, "mcp_code_mode") || strings.EqualFold(strings.TrimSpace(name), "mcp_code_mode") {
			panic(vm.NewGoError(errors.New("禁止在 mcp_code_mode 内嵌套调用 mcp_code_mode")))
		}
		args := map[string]any{}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			exported := call.Argument(1).Export()
			raw, err := json.Marshal(exported)
			if err != nil {
				panic(vm.NewGoError(fmt.Errorf("tools.call 参数无法序列化：%v", err)))
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				panic(vm.NewGoError(errors.New("tools.call 第二个参数必须是对象")))
			}
		}
		if callCount >= astraAgentMCPCodeModeMaxToolCall {
			panic(vm.NewGoError(fmt.Errorf("单次 mcp_code_mode 最多调用 %d 次 MCP 工具", astraAgentMCPCodeModeMaxToolCall)))
		}
		callCount++
		out, err := astraAgentMCPCallToolArgs(timeoutCtx, localName, args)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(out)
	}
	toolsObj := vm.NewObject()
	_ = toolsObj.Set("list", listFn)
	_ = toolsObj.Set("call", callFn)
	mcpObj := vm.NewObject()
	_ = mcpObj.Set("list", listFn)
	_ = mcpObj.Set("call", callFn)
	if err := vm.Set("tools", toolsObj); err != nil {
		return "", fmt.Errorf("mcp_code_mode 初始化 tools 失败：%v", err)
	}
	if err := vm.Set("mcp", mcpObj); err != nil {
		return "", fmt.Errorf("mcp_code_mode 初始化 mcp 失败：%v", err)
	}

	value, runErr := vm.RunProgram(prog)
	if runErr != nil {
		if timeoutCtx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("mcp_code_mode 执行超时（%s）", astraAgentMCPCodeModeTimeout)
		}
		if timeoutCtx.Err() != nil {
			return "", fmt.Errorf("mcp_code_mode 已取消：%v", timeoutCtx.Err())
		}
		if _, ok := runErr.(*goja.InterruptedError); ok {
			return "", fmt.Errorf("mcp_code_mode 已中断：%v", runErr)
		}
		return "", fmt.Errorf("mcp_code_mode 执行错误：%v", runErr)
	}
	if value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
		resultText := astraAgentMCPCodeModeFormatValue(value)
		if resultText != "" {
			if output.Len() > 0 && !strings.HasSuffix(output.String(), "\n") {
				appendOutput("\n")
			}
			appendOutput(resultText)
		}
	}
	out := strings.TrimRight(output.String(), "\n")
	if out == "" {
		return "脚本执行完成（无输出）", nil
	}
	return astraAgentMCPCodeModeClampOutput(out), nil
}

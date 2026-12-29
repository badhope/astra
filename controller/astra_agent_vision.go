package controller

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/badhope/astra/model"
)

const (
	astraAgentReadImageMaxBytes    = int64(8 << 20)
	astraAgentStepImageMaxCount    = 2
	astraAgentStepImageMaxBytes    = int64(12 << 20)
	astraAgentContextImageMaxCount = 3
	astraAgentContextImageMaxBytes = int64(12 << 20)
)

func astraAgentImageMimeByPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return ""
	}
}

func astraAgentImageInputName(inputStr string) string {
	args, raw := astraAgentWorkspaceArgs(inputStr)
	return strings.TrimSpace(astraAgentArgString(args, raw, "name", "path", "file", "image", "artifact"))
}

func astraAgentSafeWorkspaceImagePath(workDir, rel string) (string, error) {
	workDir = strings.TrimSpace(workDir)
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if workDir == "" || rel == "" || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("图片路径不合法")
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("图片路径不能跳出工作区")
	}
	cur := workDir
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return "", fmt.Errorf("图片文件不存在")
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("不支持符号链接图片")
		}
	}
	full := filepath.Join(workDir, clean)
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("图片文件不存在")
	}
	return full, nil
}

func astraAgentResolveArtifactImage(taskId int, name string) (string, int64, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", 0, "", fmt.Errorf("产物图片名不合法")
	}
	clean := astraSanitizeFileName(name)
	if clean == "" {
		return "", 0, "", fmt.Errorf("产物图片名不合法")
	}
	full := filepath.Join(astraAgentArtifactRoot, strconv.Itoa(taskId), clean)
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		return "", 0, "", fmt.Errorf("图片文件不存在")
	}
	mime := astraAgentImageMimeByPath(full)
	if mime == "" {
		return "", 0, "", fmt.Errorf("仅支持 png / jpg / jpeg / webp / gif 图片")
	}
	return full, fi.Size(), mime, nil
}

// astraAgentResolveImageInput 解析 read_image 的 name/path：支持工作区相对路径，或浏览器截图等任务产物名。
func astraAgentResolveImageInput(taskId int, workspaceDir, inputStr string) (ref, full, mime string, size int64, err error) {
	name := astraAgentImageInputName(inputStr)
	if name == "" {
		return "", "", "", 0, fmt.Errorf("read_image 需要 name 或 path 参数（工作区图片路径或产物名，例如 browser-default-3.png）")
	}
	mode := ""
	rawName := name
	if strings.HasPrefix(name, "artifact:") {
		mode = "artifact"
		name = strings.TrimSpace(strings.TrimPrefix(name, "artifact:"))
	} else if strings.HasPrefix(name, "workspace:") {
		mode = "workspace"
		name = strings.TrimSpace(strings.TrimPrefix(name, "workspace:"))
	}
	tryArtifact := func() (string, int64, string, error) {
		full, size, mime, e := astraAgentResolveArtifactImage(taskId, name)
		return full, size, mime, e
	}
	tryWorkspace := func() (string, int64, string, error) {
		full, e := astraAgentSafeWorkspaceImagePath(workspaceDir, name)
		if e != nil {
			return "", 0, "", e
		}
		mime := astraAgentImageMimeByPath(full)
		if mime == "" {
			return "", 0, "", fmt.Errorf("仅支持 png / jpg / jpeg / webp / gif 图片")
		}
		fi, e := os.Lstat(full)
		if e != nil || !fi.Mode().IsRegular() {
			return "", 0, "", fmt.Errorf("图片文件不存在")
		}
		return full, fi.Size(), mime, nil
	}
	preferArtifact := mode == "artifact" || (mode == "" && !strings.ContainsAny(name, `/\`))
	var lastErr error
	if mode != "workspace" {
		if preferArtifact {
			if full, size, mime, e := tryArtifact(); e == nil {
				return "artifact:" + filepath.Base(full), full, mime, size, nil
			} else {
				lastErr = e
			}
		}
		if mode == "" {
			if full, size, mime, e := tryWorkspace(); e == nil {
				clean := filepath.ToSlash(strings.TrimPrefix(strings.ReplaceAll(full, "\\", "/"), strings.TrimRight(strings.ReplaceAll(workspaceDir, "\\", "/"), "/")+"/"))
				return "workspace:" + clean, full, mime, size, nil
			} else {
				lastErr = e
			}
		} else if mode == "artifact" {
			// already tried
		}
	}
	if mode != "artifact" {
		if full, size, mime, e := tryWorkspace(); e == nil {
			clean := filepath.ToSlash(filepath.Clean(strings.TrimLeft(strings.ReplaceAll(name, "\\", "/"), "/")))
			return "workspace:" + clean, full, mime, size, nil
		} else if lastErr == nil {
			lastErr = e
		}
	}
	if mode == "" && !preferArtifact {
		if full, size, mime, e := tryArtifact(); e == nil {
			return "artifact:" + filepath.Base(full), full, mime, size, nil
		} else if lastErr == nil {
			lastErr = e
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("找不到图片：%s", rawName)
	}
	return "", "", "", 0, lastErr
}

func astraAgentReadImageTool(taskId int, workspaceDir, inputStr string) (string, error) {
	ref, _, mime, size, err := astraAgentResolveImageInput(taskId, workspaceDir, inputStr)
	if err != nil {
		return "", fmt.Errorf("读取图片失败：%v", err)
	}
	if size <= 0 {
		return "", fmt.Errorf("图片文件为空：%s", ref)
	}
	if size > astraAgentReadImageMaxBytes {
		return "", fmt.Errorf("图片过大（%s），单张请控制在 %s 以内", astraAgentFriendlySize(size), astraAgentFriendlySize(astraAgentReadImageMaxBytes))
	}
	return fmt.Sprintf("已读取图片：%s（%s，%s）。图片画面会附在下一步上下文中，请直接根据你看到的图片内容分析、验收或改进，不要凭空猜测；看不清可以直接说明。", ref, astraAgentFriendlySize(size), mime), nil
}

func astraAgentReadImageRefs(taskId int, workspaceDir, inputStr string) []string {
	ref, _, _, size, err := astraAgentResolveImageInput(taskId, workspaceDir, inputStr)
	if err != nil || size <= 0 || size > astraAgentReadImageMaxBytes {
		return nil
	}
	return []string{ref}
}

func astraAgentResolveImageRefPath(task *model.AstraAgentTask, ref string) (string, error) {
	if task == nil || strings.TrimSpace(ref) == "" {
		return "", fmt.Errorf("图片引用为空")
	}
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "artifact:") {
		full, _, _, err := astraAgentResolveArtifactImage(task.Id, strings.TrimPrefix(ref, "artifact:"))
		return full, err
	}
	if strings.HasPrefix(ref, "workspace:") {
		ws, ok := astraAgentTaskWorkspace(task)
		if !ok {
			return "", fmt.Errorf("工作区不可用")
		}
		rel := strings.TrimPrefix(ref, "workspace:")
		full, err := astraAgentSafeWorkspaceImagePath(ws, rel)
		if err != nil {
			return "", err
		}
		if astraAgentImageMimeByPath(full) == "" {
			return "", fmt.Errorf("不支持的图片格式")
		}
		return full, nil
	}
	return "", fmt.Errorf("未知图片引用")
}

func astraAgentLoadImageDataURL(task *model.AstraAgentTask, ref string, maxBytes int64) (string, int64, error) {
	full, err := astraAgentResolveImageRefPath(task, ref)
	if err != nil {
		return "", 0, err
	}
	mime := astraAgentImageMimeByPath(full)
	if mime == "" {
		return "", 0, fmt.Errorf("不支持的图片格式")
	}
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		return "", 0, fmt.Errorf("图片文件不存在")
	}
	if fi.Size() <= 0 {
		return "", 0, fmt.Errorf("图片文件为空")
	}
	if maxBytes > 0 && fi.Size() > maxBytes {
		return "", 0, fmt.Errorf("图片超过上下文大小限制")
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return "", 0, err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), int64(len(raw)), nil
}

func astraAgentStepImageURLs(task *model.AstraAgentTask, refs []string, maxCount int, maxBytes int64) []string {
	if task == nil || len(refs) == 0 || maxCount <= 0 || maxBytes <= 0 {
		return nil
	}
	out := make([]string, 0, maxCount)
	var total int64
	for _, ref := range refs {
		if len(out) >= maxCount {
			break
		}
		remaining := maxBytes - total
		if remaining <= 0 {
			break
		}
		url, n, err := astraAgentLoadImageDataURL(task, ref, remaining)
		if err != nil || n <= 0 {
			continue
		}
		total += n
		out = append(out, url)
	}
	return out
}

// astraAgentStepImageMessage 给单步工具结果追加一条带 image_url 的用户消息，让视觉模型立即看到图片。
func astraAgentStepImageMessage(task *model.AstraAgentTask, st astraAgentStep) map[string]any {
	if task == nil || len(st.Images) == 0 {
		return nil
	}
	urls := astraAgentStepImageURLs(task, st.Images, astraAgentStepImageMaxCount, astraAgentStepImageMaxBytes)
	if len(urls) == 0 {
		return nil
	}
	parts := make([]any, 0, len(urls)+1)
	parts = append(parts, map[string]any{
		"type": "text",
		"text": fmt.Sprintf("图片内容（来自第 %d 步 %s，请结合图片实际画面继续分析或验收，不要猜测）：", st.Index, st.Action),
	})
	for _, u := range urls {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": u},
		})
	}
	return map[string]any{"role": "user", "content": parts}
}

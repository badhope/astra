package controller

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// astraAgentWorkspaceAttachmentRelPaths 为任务附件生成确定性的工作区相对路径。
// 同一条消息内重名文件自动追加 -2、-3；PDF/Word/Excel/PPT 的浏览器提取文本统一存为 .txt，
// 避免把纯文本误命名成 .pdf/.docx 后被 read_pdf 当成原始二进制解析。
func astraAgentWorkspaceAttachmentRelPaths(atts []astraAgentAttachment) []string {
	out := make([]string, len(atts))
	used := map[string]bool{}
	for i, a := range atts {
		if a.Kind != "text" && a.Kind != "image" {
			continue
		}
		name := astraSanitizeFileName(a.Name)
		if name == "" || name == "." || name == ".." {
			if a.Kind == "image" {
				name = "image.png"
			} else {
				name = "attachment.txt"
			}
		}
		if a.Kind == "text" {
			low := strings.ToLower(name)
			for _, ext := range []string{".pdf", ".docx", ".xlsx", ".pptx"} {
				if strings.HasSuffix(low, ext) {
					name += ".txt"
					break
				}
			}
			if filepath.Ext(name) == "" {
				name += ".txt"
			}
		} else if filepath.Ext(name) == "" {
			name += astraAgentAttachmentImageExt(a.DataUrl)
		}
		base, ext := name, filepath.Ext(name)
		if ext != "" {
			base = strings.TrimSuffix(name, ext)
		}
		cand := name
		for n := 2; used[strings.ToLower(cand)]; n++ {
			cand = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		used[strings.ToLower(cand)] = true
		out[i] = "attachments/" + cand
	}
	return out
}

func astraAgentAttachmentImageExt(dataUrl string) string {
	low := strings.ToLower(strings.TrimSpace(dataUrl))
	switch {
	case strings.HasPrefix(low, "data:image/jpeg"), strings.HasPrefix(low, "data:image/jpg"):
		return ".jpg"
	case strings.HasPrefix(low, "data:image/webp"):
		return ".webp"
	case strings.HasPrefix(low, "data:image/gif"):
		return ".gif"
	default:
		return ".png"
	}
}

func astraAgentAttachmentBytes(a astraAgentAttachment) ([]byte, error) {
	switch a.Kind {
	case "text":
		if strings.TrimSpace(a.Text) == "" {
			return nil, fmt.Errorf("没有可保存的文字内容")
		}
		return []byte(a.Text), nil
	case "image":
		du := strings.TrimSpace(a.DataUrl)
		comma := strings.Index(du, ";base64,")
		if !strings.HasPrefix(du, "data:image/") || comma <= len("data:image/") {
			return nil, fmt.Errorf("图片附件格式无效")
		}
		payload := strings.NewReplacer("\n", "", "\r", "", " ", "", "\t", "").Replace(du[comma+len(";base64,"):])
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(data) == 0 {
			return nil, fmt.Errorf("图片数据损坏")
		}
		return data, nil
	default:
		return nil, fmt.Errorf("不支持的附件类型：%s", a.Kind)
	}
}

// astraAgentMaterializeAttachments 把用户上传的文本/图片附件落到任务工作区 attachments/ 目录，
// 让 run_python / run_command / read_file 等真实处理完整文件，而不再只依赖提示词里的截断文本。
// 已存在的同名文件不会覆盖，保留断点续跑或 Agent 修改后的版本。
func astraAgentMaterializeAttachments(workDir string, atts []astraAgentAttachment) ([]string, error) {
	if len(atts) == 0 {
		return nil, nil
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return nil, err
	}
	rels := astraAgentWorkspaceAttachmentRelPaths(atts)
	saved := make([]string, 0, len(atts))
	failed := make([]string, 0)
	for i, a := range atts {
		if a.Kind != "text" && a.Kind != "image" {
			continue
		}
		if i >= len(rels) {
			continue
		}
		rel := rels[i]
		if rel == "" {
			rel = "attachments/" + astraSanitizeFileName(a.Name)
		}
		if rel == "attachments/" || rel == "attachments/." {
			continue
		}
		full, e := astraAgentEnsureWorkspaceParentDirs(workDir, rel)
		if e != nil {
			failed = append(failed, a.Name+"："+e.Error())
			continue
		}
		if fi, le := os.Lstat(full); le == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				failed = append(failed, a.Name+"：目标路径是符号链接")
				continue
			}
			if fi.Mode().IsRegular() {
				// 已存在（重跑/追问/用户或 Agent 已修改过）不覆盖。
				saved = append(saved, rel)
				continue
			}
			failed = append(failed, a.Name+"：目标路径不是普通文件")
			continue
		} else if !os.IsNotExist(le) {
			failed = append(failed, a.Name+"："+le.Error())
			continue
		}
		data, de := astraAgentAttachmentBytes(a)
		if de != nil {
			failed = append(failed, a.Name+"："+de.Error())
			continue
		}
		f, oe := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if oe != nil {
			failed = append(failed, a.Name+"："+oe.Error())
			continue
		}
		_, we := f.Write(data)
		ce := f.Close()
		if we != nil || ce != nil {
			_ = os.Remove(full)
			if we != nil {
				failed = append(failed, a.Name+"："+we.Error())
			} else {
				failed = append(failed, a.Name+"："+ce.Error())
			}
			continue
		}
		_ = astraAgentChown(full, uid, gid)
		_ = os.Chmod(full, 0o600)
		saved = append(saved, rel)
	}
	if len(failed) > 0 {
		return saved, fmt.Errorf("部分附件保存失败：%s", strings.Join(failed, "；"))
	}
	return saved, nil
}

func astraAgentFriendlyBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

// astraAgentWorkspaceAttachmentFiles 扫描工作区 attachments/ 目录，生成给 Agent 的附件清单。
func astraAgentWorkspaceAttachmentFiles(workDir string) []string {
	dir := filepath.Join(workDir, astraAgentAttachmentDirName)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	lines := make([]string, 0, 12)
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		if len(lines) >= 20 {
			lines = append(lines, "…等更多附件")
			break
		}
		fi, e := os.Lstat(filepath.Join(dir, n))
		if e != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			continue
		}
		lines = append(lines, fmt.Sprintf("attachments/%s（%s）", n, astraAgentFriendlyBytes(fi.Size())))
	}
	return lines
}

// astraAgentWorkspaceAttachmentPrompt 返回系统提示里的工作区附件说明。
func astraAgentWorkspaceAttachmentPrompt(workDir string) string {
	files := astraAgentWorkspaceAttachmentFiles(workDir)
	if len(files) == 0 {
		return ""
	}
	return "\n\n【工作区附件】用户上传的附件已保存到任务工作区，可直接用 read_file / read_pdf / run_python / run_command 处理（完整数据以这些文件为准；PDF/Word/Excel/PPT 附件保存的是浏览器提取出的纯文本 .txt，原始 PDF 才用 read_pdf）：\n- " + strings.Join(files, "\n- ")
}

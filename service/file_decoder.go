package service

import (
	"fmt"
	"io"
	"mime"
	"path"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/logger"
	"github.com/badhope/astra/relaykit/types"
	"github.com/gabriel-vasile/mimetype"

	"github.com/gin-gonic/gin"
)

// mimeTypeFromContentType 解析响应的 Content-Type，去掉参数并拒绝空值/octet-stream。
func mimeTypeFromContentType(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "application/octet-stream"
	}
	if parsed, _, err := mime.ParseMediaType(raw); err == nil {
		raw = parsed
	} else if i := strings.Index(raw, ";"); i != -1 {
		raw = strings.TrimSpace(raw[:i])
	}
	if raw == "" {
		return "application/octet-stream"
	}
	return raw
}

// mimeTypeFromContentDisposition 优先用 mime.ParseMediaType 解析文件名（支持引号、
// RFC 2231 filename* 与转义），失败时再回退到旧的 filename= 扫描。
func mimeTypeFromContentDisposition(cd string) string {
	mtFromName := func(name string) string {
		name = strings.TrimSpace(name)
		if name == "" {
			return "application/octet-stream"
		}
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/"))), ".")
		if ext == "" {
			return "application/octet-stream"
		}
		return GetMimeTypeByExtension(ext)
	}
	if cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if name := params["filename"]; name != "" {
				return mtFromName(name)
			}
			if name := params["filename*"]; name != "" {
				return mtFromName(name)
			}
		}
		for part := range strings.SplitSeq(cd, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(strings.ToLower(part), "filename=") {
				name := strings.TrimSpace(strings.TrimPrefix(part, "filename="))
				if len(name) > 2 && name[0] == '"' && name[len(name)-1] == '"' {
					name = name[1 : len(name)-1]
				}
				return mtFromName(name)
			}
		}
	}
	return "application/octet-stream"
}

// sniffFileType 用成熟 mimetype 库嗅探内容类型，覆盖标准库 http.DetectContentType
// 不认识的 WebP/HEIC/HEIF/AVIF/Office/EPUB 等；最后再用图片解码器兜底尺寸格式。
func sniffFileType(data []byte) string {
	if len(data) == 0 {
		return "application/octet-stream"
	}
	if detected := mimetype.Detect(data); detected != nil {
		mt := mimeTypeFromContentType(detected.String())
		if mt != "" && mt != "application/octet-stream" {
			return mt
		}
	}
	if _, format, err := decodeImageConfig(data); err == nil && format != "" {
		switch strings.ToLower(format) {
		case "jpeg", "jpg":
			return "image/jpeg"
		case "png", "gif", "webp", "heif", "heic":
			return "image/" + strings.ToLower(format)
		case "bmp", "tiff":
			return "image/" + strings.ToLower(format)
		default:
			return "image/" + strings.ToLower(format)
		}
	}
	return "application/octet-stream"
}

// GetFileTypeFromUrl 获取文件类型，返回 mime type， 例如 image/jpeg, image/png, image/gif, image/bmp, image/tiff, application/pdf
// 如果获取失败，返回 application/octet-stream
func GetFileTypeFromUrl(c *gin.Context, url string, reason ...string) (string, error) {
	response, err := DoDownloadRequest(url, []string{"get_mime_type", strings.Join(reason, ", ")}...)
	if err != nil {
		common.SysLog(common.LogText("fail to get file type from url: %s, error: %s", url, err.Error()))
		return "", err
	}
	defer response.Body.Close()

	if response.StatusCode != 200 {
		logger.LogError(c, common.LogText("failed to download file from %s, status code: %d", url, response.StatusCode))
		return "", fmt.Errorf("failed to download file, status code: %d", response.StatusCode)
	}

	if mt := mimeTypeFromContentType(response.Header.Get("Content-Type")); mt != "application/octet-stream" {
		return mt, nil
	}
	if mt := mimeTypeFromContentDisposition(response.Header.Get("Content-Disposition")); mt != "application/octet-stream" {
		return mt, nil
	}
	if mt := guessMimeTypeFromURL(url); mt != "application/octet-stream" {
		return mt, nil
	}
	// 读取最多 64KB 做内容嗅探；mimetype 覆盖 PDF/图片/Office/音视频/HEIC 等格式。
	readData, err := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	if err == nil && len(readData) > 0 {
		return sniffFileType(readData), nil
	}
	// Fallback
	return "application/octet-stream", nil
}

// GetFileBase64FromUrl 从 URL 获取文件的 base64 编码数据
// Deprecated: 请使用 GetBase64Data 配合 types.NewURLFileSource 替代
// 此函数保留用于向后兼容，内部已重构为调用统一的文件服务
func GetFileBase64FromUrl(c *gin.Context, url string, reason ...string) (*types.LocalFileData, error) {
	source := types.NewURLFileSource(url)
	cachedData, err := LoadFileSource(c, source, reason...)
	if err != nil {
		return nil, err
	}

	// 转换为旧的 LocalFileData 格式以保持兼容
	base64Data, err := cachedData.GetBase64Data()
	if err != nil {
		return nil, err
	}
	return &types.LocalFileData{
		Base64Data: base64Data,
		MimeType:   cachedData.MimeType,
		Size:       cachedData.Size,
		Url:        url,
	}, nil
}

func GetMimeTypeByExtension(ext string) string {
	// Convert to lowercase for case-insensitive comparison
	ext = strings.ToLower(ext)
	switch ext {
	// Text files
	case "txt", "md", "markdown", "csv", "json", "xml", "html", "htm":
		return "text/plain"

	// Image files
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "jfif":
		return "image/jpeg"
	case "heic":
		return "image/heic"
	case "heif":
		return "image/heif"

	// Audio files
	case "mp3":
		return "audio/mp3"
	case "wav":
		return "audio/wav"
	case "mpeg":
		return "audio/mpeg"

	// Video files
	case "mp4":
		return "video/mp4"
	case "wmv":
		return "video/wmv"
	case "flv":
		return "video/flv"
	case "mov":
		return "video/mov"
	case "mpg":
		return "video/mpg"
	case "avi":
		return "video/avi"
	case "mpegps":
		return "video/mpegps"

	// Document files
	case "pdf":
		return "application/pdf"

	default:
		// 其余扩展名交给标准库 mime.TypeByExtension（Go 内置表 + 系统 mime.types），
		// 覆盖 webp/avif/bmp/tiff/svg 等格式；去掉 charset 等参数保持纯 MIME。
		if mt := mime.TypeByExtension("." + ext); mt != "" {
			if base, _, err := mime.ParseMediaType(mt); err == nil {
				return base
			}
			return mt
		}
		return "application/octet-stream" // Default for unknown types
	}
}

package officeapp

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var officeMIME = map[string]string{
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".docm": "application/vnd.ms-word.document.macroEnabled.12",
	".dot":  "application/msword",
	".dotx": "application/vnd.openxmlformats-officedocument.wordprocessingml.template",
	".dotm": "application/vnd.ms-word.template.macroEnabled.12",
	".odt":  "application/vnd.oasis.opendocument.text",
	".rtf":  "application/rtf",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xlsm": "application/vnd.ms-excel.sheet.macroEnabled.12",
	".xlsb": "application/vnd.ms-excel.sheet.binary.macroEnabled.12",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".csv":  "text/csv",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".pptm": "application/vnd.ms-powerpoint.presentation.macroEnabled.12",
	".pps":  "application/vnd.ms-powerpoint",
	".ppsx": "application/vnd.openxmlformats-officedocument.presentationml.slideshow",
	".pot":  "application/vnd.ms-powerpoint",
	".potx": "application/vnd.openxmlformats-officedocument.presentationml.template",
	".odp":  "application/vnd.oasis.opendocument.presentation",
}

func supportedExt(name string) bool {
	_, ok := officeMIME[strings.ToLower(filepath.Ext(name))]
	return ok
}

func mimeFor(name string) string {
	if mime, ok := officeMIME[strings.ToLower(filepath.Ext(name))]; ok {
		return mime
	}
	return "application/octet-stream"
}

func sanitizeUserPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("缺少文件路径")
	}
	if strings.Contains(raw, "\x00") {
		return "", fmt.Errorf("非法路径")
	}
	slash := path.Clean("/" + strings.TrimPrefix(strings.ReplaceAll(raw, "\\", "/"), "/"))
	if !strings.HasPrefix(raw, "/") && !strings.HasPrefix(strings.ReplaceAll(raw, "\\", "/"), "/") {
		return "", fmt.Errorf("文件路径必须是绝对路径")
	}
	if strings.Contains(slash, "/../") || strings.HasSuffix(slash, "/..") {
		return "", fmt.Errorf("非法路径")
	}
	if !strings.HasPrefix(slash, "/vol") {
		return "", fmt.Errorf("仅支持预览存储空间中的文件")
	}
	return slash, nil
}

func inspectOfficeFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsPermission(err) {
			return nil, fmt.Errorf("应用无权读取该文件，请先在应用设置中授权对应目录")
		}
		return nil, fmt.Errorf("文件不存在或无法访问")
	}
	if info.IsDir() {
		return nil, fmt.Errorf("不能预览文件夹")
	}
	if !supportedExt(path) {
		return nil, fmt.Errorf("暂不支持该文件类型")
	}
	return info, nil
}

func safeDownloadName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.ReplaceAll(name, "\"", "")
	if name == "" || name == "." || name == ".." {
		return "document.bin"
	}
	return name
}

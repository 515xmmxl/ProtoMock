package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

// handleHTTPFile 以流式方式返回本地响应文件，不把文件内容读入内存或日志。
func (e *Engine) handleHTTPFile(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, resp *config.HTTPResponse, headers map[string]string, body string, start time.Time) {
	filePath := e.responseFilePath(resp.BodyFile)
	file, err := os.Open(filePath)
	if err != nil {
		reason := err.Error()
		if os.IsNotExist(err) {
			reason = "响应文件不存在"
		}
		e.writeFileError(w, r, project, cr, resp.BodyFile, reason, body, start)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		e.writeFileError(w, r, project, cr, resp.BodyFile, err.Error(), body, start)
		return
	}
	if info.IsDir() {
		e.writeFileError(w, r, project, cr, resp.BodyFile, "路径是目录，不是文件", body, start)
		return
	}

	hasContentType := false
	for key, value := range headers {
		w.Header().Set(key, value)
		if strings.EqualFold(key, "Content-Type") {
			hasContentType = true
		}
	}
	if !hasContentType {
		contentType := mime.TypeByExtension(filepath.Ext(filePath))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		if (strings.HasPrefix(contentType, "text/") || contentType == "application/json") && !strings.Contains(contentType, "charset") {
			contentType += "; charset=utf-8"
		}
		w.Header().Set("Content-Type", contentType)
		headers["Content-Type"] = contentType
	}
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(resp.Status)
	_, _ = io.Copy(w, file)

	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          resp.Status,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: headers,
		ResponseBody:    fmt.Sprintf("[文件响应] %s（%s）", resp.BodyFile, formatFileSize(info.Size())),
	}, start)
}

func (e *Engine) writeFileError(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, bodyFile, reason, body string, start time.Time) {
	payload, _ := json.Marshal(map[string]string{
		"error": "读取响应文件失败: " + reason,
		"file":  bodyFile,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(payload)
	slog.Warn("读取响应文件失败", "route", cr.route.Name, "file", bodyFile, "reason", reason)
	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          http.StatusInternalServerError,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		ResponseBody:    string(payload),
	}, start)
}

func formatFileSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

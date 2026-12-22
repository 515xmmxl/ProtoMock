package openbrowser

import (
	"os/exec"
	"runtime"
)

// Open 使用系统默认浏览器打开指定 URL，由调用方决定是否忽略错误。
func Open(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

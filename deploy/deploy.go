// Author: DaiYunLai
// Created: 2026-12-10 22:15:00 +08:00
// Description: 内嵌 Linux/macOS 与 Windows 执行机器接入安装脚本供服务端直接分发。

// Package deploy embeds machine-facing deployment assets so the server can
// serve them directly, e.g. curl -fsSL https://host/runners/install.sh.
package deploy

import (
	"bytes"
	"embed"
)

//go:embed bind-cli.sh bind-cli.ps1
var Files embed.FS

// BindCLIScript returns the bind-cli.sh installer content.
func BindCLIScript() []byte {
	data, err := Files.ReadFile("bind-cli.sh")
	if err != nil {
		return nil
	}
	return data
}

// BindCLIPowerShellScript returns the bind-cli.ps1 Windows installer content.
func BindCLIPowerShellScript() []byte {
	data, err := Files.ReadFile("bind-cli.ps1")
	if err != nil {
		return nil
	}
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
}

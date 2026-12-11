// Author: DaiYunLai
// Created: 2026-12-10 22:50:00 +08:00
// Description: 验证 Windows .cmd 包装脚本展开与环境变量同步行为的单元测试。

package runtime

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseWindowsCmdShim_NvmdSiblingExe(t *testing.T) {
	cmdPath := `C:\Users\demo\.nvmd\bin\codex.cmd`
	content := []byte("@echo off\r\n\"%~dpn0.exe\" %*\r\n")
	wantExe := cleanShimFilesystemPath(`C:\Users\demo\.nvmd\bin\codex.exe`)
	argv, env, ok := parseWindowsCmdShim(cmdPath, content, func(p string) bool {
		return p == wantExe
	}, nil)
	if !ok {
		t.Fatal("expected nvmd sibling exe shim to parse")
	}
	if !reflect.DeepEqual(argv, []string{wantExe}) {
		t.Fatalf("argv = %#v, want [%q]", argv, wantExe)
	}
	if len(env) != 0 {
		t.Fatalf("unexpected extra env: %#v", env)
	}
}

func TestParseWindowsCmdShim_DeepSeekElectronShim(t *testing.T) {
	cmdPath := `E:\AppTools\DeepSeek Harness\resources\runtime\cli\bin\dsh.cmd`
	content := []byte("@echo off\r\nsetlocal DisableDelayedExpansion\r\nset \"ELECTRON_RUN_AS_NODE=1\"\r\n\"%~dp0..\\..\\..\\..\\DeepSeek Harness.exe\" --expose-internals \"%~dp0..\\..\\..\\app.asar\\dsh\\node_modules\\@deepseek-ai\\dsh-desktop-host\\lib\\cli.js\" %*\r\nexit /b %errorlevel%\r\n")
	wantExe := cleanShimFilesystemPath(`E:\AppTools\DeepSeek Harness\DeepSeek Harness.exe`)
	wantScript := cleanShimFilesystemPath(`E:\AppTools\DeepSeek Harness\resources\app.asar\dsh\node_modules\@deepseek-ai\dsh-desktop-host\lib\cli.js`)
	argv, env, ok := parseWindowsCmdShim(cmdPath, content, func(p string) bool {
		// Only the Electron executable is checked on disk; app.asar files live inside the asar archive.
		return p == wantExe
	}, nil)
	if !ok {
		t.Fatal("expected DeepSeek Harness .cmd shim to parse")
	}
	wantArgv := []string{wantExe, "--expose-internals", wantScript}
	if !reflect.DeepEqual(argv, wantArgv) {
		t.Fatalf("argv = %#v, want %#v", argv, wantArgv)
	}
	if env["ELECTRON_RUN_AS_NODE"] != "1" {
		t.Fatalf("env = %#v, want ELECTRON_RUN_AS_NODE=1", env)
	}
}

func TestParseWindowsCmdShim_NpmShim(t *testing.T) {
	cmdPath := `C:\Users\demo\AppData\Roaming\npm\opencode.cmd`
	content := []byte("@ECHO off\r\nGOTO start\r\n:find_dp0\r\nSET dp0=%~dp0\r\nEXIT /b\r\n:start\r\nSETLOCAL\r\nCALL :find_dp0\r\n\r\nIF EXIST \"%dp0%\\node.exe\" (\r\n  SET \"_prog=%dp0%\\node.exe\"\r\n) ELSE (\r\n  SET \"_prog=node\"\r\n  SET PATHEXT=%PATHEXT:;.JS;=;%\r\n)\r\n\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\node_modules\\opencode-ai\\bin\\opencode\" %*\r\n")
	wantNode := cleanShimFilesystemPath(`C:\Program Files\nodejs\node.exe`)
	wantScript := cleanShimFilesystemPath(`C:\Users\demo\AppData\Roaming\npm\node_modules\opencode-ai\bin\opencode`)
	argv, env, ok := parseWindowsCmdShim(cmdPath, content, func(string) bool {
		return false
	}, func() (string, error) {
		return wantNode, nil
	})
	if !ok {
		t.Fatal("expected npm cmd-shim to parse")
	}
	wantArgv := []string{wantNode, wantScript}
	if !reflect.DeepEqual(argv, wantArgv) {
		t.Fatalf("argv = %#v, want %#v", argv, wantArgv)
	}
	if len(env) != 0 {
		t.Fatalf("unexpected static env from npm shim: %#v", env)
	}
}

func TestSyncWindowsHomeEnvValues(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	tmp := filepath.Join(t.TempDir(), "tmp")
	env := []string{"Path=/usr/bin", "HOME=" + home, "TMPDIR=" + tmp, "USERPROFILE=/old/user"}
	env = syncWindowsHomeEnvWithOS("windows", env)
	if got := lookupEnvSliceForOS("windows", env, "USERPROFILE"); got != filepath.FromSlash(home) {
		t.Fatalf("USERPROFILE = %q, want %q", got, filepath.FromSlash(home))
	}
	if got := lookupEnvSliceForOS("windows", env, "TEMP"); got != filepath.FromSlash(tmp) {
		t.Fatalf("TEMP = %q, want %q", got, filepath.FromSlash(tmp))
	}
	if got := lookupEnvSliceForOS("windows", env, "TMP"); got != filepath.FromSlash(tmp) {
		t.Fatalf("TMP = %q, want %q", got, filepath.FromSlash(tmp))
	}
	updated := upsertEnvForOS("windows", []string{"Path=C:\\Windows"}, "PATH", "D:\\bin")
	if len(updated) != 1 || !strings.HasPrefix(updated[0], "PATH=") {
		t.Fatalf("case-insensitive upsert failed: %#v", updated)
	}
}

func TestWindowsPythonLaunchAndHookRewrite(t *testing.T) {
	hook := `C:/Users/demo/.agentflow/guard.py`
	if got := windowsPythonScriptLaunch(`C:\Users\demo\.pyenv\pyenv-win\versions\3.12.5\python.exe`, hook); got != `C:/Users/demo/.pyenv/pyenv-win/versions/3.12.5/python.exe "C:/Users/demo/.agentflow/guard.py"` {
		t.Fatalf("space-free python launch = %q", got)
	}
	if got := windowsPythonScriptLaunch(`C:\Program Files\Python312\python.exe`, hook); got != `python.exe "C:/Users/demo/.agentflow/guard.py"` {
		t.Fatalf("spaced python launch = %q", got)
	}

	py := `C:\Users\demo\Python312\python.exe`
	escapedArg := `hooks.PreToolUse=[{hooks=[{type="command",command="python3 \"C:/Users/demo/codex-native-guard.py\" allow-subagents shell",timeout=5}]}]`
	wantEscaped := `hooks.PreToolUse=[{hooks=[{type="command",command="C:/Users/demo/Python312/python.exe \"C:/Users/demo/codex-native-guard.py\" allow-subagents shell",timeout=5}]}]`
	if got := rewriteWindowsCodexPythonHookArg(escapedArg, py); got != wantEscaped {
		t.Fatalf("escaped hook rewrite = %q\nwant = %q", got, wantEscaped)
	}

	singleArg := `hooks.PreToolUse=[{hooks=[{type="command",command="python3 'C:/Users/demo/guard.py'",timeout=5}]}]`
	wantSingle := `hooks.PreToolUse=[{hooks=[{type="command",command="C:/Users/demo/Python312/python.exe \"C:/Users/demo/guard.py\"",timeout=5}]}]`
	if got := rewriteWindowsCodexPythonHookArg(singleArg, py); got != wantSingle {
		t.Fatalf("single-quoted hook rewrite = %q\nwant = %q", got, wantSingle)
	}
}

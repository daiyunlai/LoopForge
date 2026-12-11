// Author: DaiYunLai
// Created: 2026-12-10 22:50:00 +08:00
// Description: 解析并直接展开 Windows .cmd/.bat CLI 包装脚本，绕过 cmd.exe 命令行长度与引号限制。

package runtime

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	goruntime "runtime"
	"strings"
)

const maxWindowsCmdShimBytes = 32 << 10

// unwrapWindowsCmdShim resolves a .cmd/.bat CLI wrapper (such as npm shims or
// Electron launchers like dsh.cmd) to its direct executable + arguments +
// static environment variables so CreateProcess runs without cmd.exe's 8191
// character limit or shell quoting hazards.
func unwrapWindowsCmdShim(argv []string) ([]string, map[string]string) {
	if goruntime.GOOS != "windows" || len(argv) == 0 {
		return argv, nil
	}
	bin := strings.TrimSpace(argv[0])
	if bin == "" {
		return argv, nil
	}
	if filepath.Ext(bin) == "" || !strings.ContainsAny(bin, `\/`) {
		if resolved, err := exec.LookPath(bin); err == nil && resolved != "" {
			bin = resolved
		}
	}
	ext := strings.ToLower(filepath.Ext(bin))
	if ext != ".cmd" && ext != ".bat" {
		return argv, nil
	}
	info, err := os.Stat(bin)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxWindowsCmdShimBytes {
		return argv, nil
	}
	content, err := os.ReadFile(bin)
	if err != nil {
		return argv, nil
	}
	prefix, extraEnv, ok := parseWindowsCmdShim(bin, content, func(p string) bool {
		fi, statErr := os.Stat(p)
		return statErr == nil && fi.Mode().IsRegular()
	}, func() (string, error) {
		return exec.LookPath("node.exe")
	})
	if !ok {
		return argv, nil
	}
	out := make([]string, 0, len(prefix)+len(argv)-1)
	out = append(out, prefix...)
	out = append(out, argv[1:]...)
	return out, extraEnv
}

func parseWindowsCmdShim(cmdPath string, content []byte, statExe func(string) bool, lookPathNode func() (string, error)) ([]string, map[string]string, bool) {
	if len(content) == 0 || len(content) > maxWindowsCmdShimBytes {
		return nil, nil, false
	}
	cmdNorm := strings.ReplaceAll(strings.TrimSpace(cmdPath), `\`, "/")
	cmdExt := path.Ext(cmdNorm)
	if cmdExt == "" {
		return nil, nil, false
	}
	dp0 := strings.TrimRight(path.Dir(cmdNorm), "/")
	dpn0 := strings.TrimSuffix(cmdNorm, cmdExt)

	extraEnv := map[string]string{}
	var invokeLine string
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "::") || startsWithFold(line, "rem ") || strings.HasPrefix(line, "@rem ") {
			continue
		}
		if key, val, ok := parseStaticBatchSet(line); ok {
			extraEnv[key] = val
		}
		if strings.Contains(line, "%*") && invokeLine == "" {
			invokeLine = line
		}
	}
	if invokeLine == "" {
		return nil, nil, false
	}
	if idx := lastUnquotedAmpersand(invokeLine); idx >= 0 {
		invokeLine = invokeLine[idx+1:]
	}
	if idx := strings.Index(invokeLine, "%*"); idx >= 0 {
		invokeLine = invokeLine[:idx]
	}
	tokens := splitBatchCommandTokens(strings.TrimSpace(invokeLine))
	if len(tokens) == 0 {
		return nil, nil, false
	}

	expanded := make([]string, 0, len(tokens))
	hasPathExpansion := make([]bool, 0, len(tokens))
	for _, tok := range tokens {
		exp, replaced := expandBatchShimToken(tok, dp0, dpn0)
		expanded = append(expanded, exp)
		hasPathExpansion = append(hasPathExpansion, replaced)
	}

	head := expanded[0]
	cleanArgs := func() []string {
		args := make([]string, 0, len(expanded)-1)
		for i := 1; i < len(expanded); i++ {
			arg := expanded[i]
			if hasPathExpansion[i] {
				arg = cleanShimFilesystemPath(arg)
			}
			args = append(args, arg)
		}
		return args
	}

	headLower := strings.ToLower(head)
	if headLower == "%_prog%" || headLower == "node" || headLower == "node.exe" || strings.HasSuffix(strings.ReplaceAll(headLower, `\`, "/"), "/node.exe") {
		nodeExe := ""
		siblingNode := cleanShimFilesystemPath(dp0 + "/node.exe")
		if statExe != nil && statExe(siblingNode) {
			nodeExe = siblingNode
		} else if headLower != "%_prog%" && headLower != "node" && headLower != "node.exe" {
			cand := cleanShimFilesystemPath(head)
			if statExe != nil && statExe(cand) {
				nodeExe = cand
			}
		}
		if nodeExe == "" && lookPathNode != nil {
			if resolved, err := lookPathNode(); err == nil && strings.TrimSpace(resolved) != "" {
				nodeExe = resolved
			}
		}
		if nodeExe == "" {
			return nil, nil, false
		}
		return append([]string{nodeExe}, cleanArgs()...), extraEnv, true
	}

	exeCand := cleanShimFilesystemPath(head)
	if strings.EqualFold(path.Ext(strings.ReplaceAll(exeCand, `\`, "/")), ".exe") && statExe != nil && statExe(exeCand) {
		return append([]string{exeCand}, cleanArgs()...), extraEnv, true
	}
	return nil, nil, false
}

func startsWithFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func parseStaticBatchSet(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(line, "@"))
	if !startsWithFold(trimmed, "set ") {
		return "", "", false
	}
	rest := strings.TrimSpace(trimmed[4:])
	if rest == "" || strings.HasPrefix(rest, "/") {
		return "", "", false
	}
	if len(rest) >= 2 && rest[0] == '"' && rest[len(rest)-1] == '"' {
		rest = rest[1 : len(rest)-1]
	}
	key, val, ok := strings.Cut(rest, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, " \t\"") {
		return "", "", false
	}
	upper := strings.ToUpper(key)
	if upper == "DP0" || upper == "_PROG" || upper == "PATHEXT" {
		return "", "", false
	}
	if strings.Contains(val, "%") {
		return "", "", false
	}
	return key, val, true
}

func lastUnquotedAmpersand(line string) int {
	inQuotes := false
	last := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuotes = !inQuotes
		case '&':
			if !inQuotes {
				last = i
			}
		}
	}
	return last
}

func splitBatchCommandTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	inQuotes := false
	hasToken := false
	flush := func() {
		if hasToken || cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
			hasToken = false
		}
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '"' {
			inQuotes = !inQuotes
			hasToken = true
			continue
		}
		if !inQuotes && (ch == ' ' || ch == '\t') {
			flush()
			continue
		}
		cur.WriteByte(ch)
		hasToken = true
	}
	flush()
	return tokens
}

func expandBatchShimToken(tok, dp0, dpn0 string) (string, bool) {
	replaced := false
	for _, repl := range []struct {
		needle string
		val    string
	}{
		{"%~dpn0", dpn0},
		{"%~dp0", dp0 + "/"},
		{"%dp0%\\", dp0 + "/"},
		{"%dp0%/", dp0 + "/"},
		{"%dp0%", dp0},
	} {
		if next, ok := replaceFoldAll(tok, repl.needle, repl.val); ok {
			tok = next
			replaced = true
		}
	}
	return tok, replaced
}

func replaceFoldAll(s, old, repl string) (string, bool) {
	if old == "" {
		return s, false
	}
	var out strings.Builder
	matched := false
	i := 0
	for i <= len(s)-len(old) {
		if strings.EqualFold(s[i:i+len(old)], old) {
			out.WriteString(repl)
			i += len(old)
			matched = true
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	if !matched {
		return s, false
	}
	out.WriteString(s[i:])
	return out.String(), true
}

func cleanShimFilesystemPath(raw string) string {
	slash := strings.ReplaceAll(raw, `\`, "/")
	unc := strings.HasPrefix(slash, "//")
	cleaned := path.Clean(slash)
	if unc && !strings.HasPrefix(cleaned, "//") {
		cleaned = "/" + cleaned
	}
	if goruntime.GOOS == "windows" {
		return filepath.FromSlash(cleaned)
	}
	return cleaned
}

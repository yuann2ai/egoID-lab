//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func setup(cmd *exec.Cmd)           { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func systemTool(name string) string { return filepath.Join(os.Getenv("SystemRoot"), "System32", name) }
func message(title, text string, question bool) bool {
	dll := syscall.NewLazyDLL(systemTool("user32.dll"))
	body, _ := syscall.UTF16PtrFromString(text)
	caption, _ := syscall.UTF16PtrFromString(title)
	opt := uintptr(0x40)
	if question {
		opt = 0x24 | 0x100
	}
	result, _, _ := dll.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(caption)), opt)
	return result == 6
}
func discoverHome() loc {
	home, _ := os.UserHomeDir()
	base := os.Getenv("LOCALAPPDATA")
	return loc{filepath.Join(base, "Google", "Chrome", "User Data"), filepath.Join(base, "Citro Labs", "ego lite", "User Data"), filepath.Join(base, "ChromeToEgo"), filepath.Join(home, ".local", "share", "ego", "active_version_dir", "ego-browser.exe")}
}
func running(chrome bool) (bool, error) {
	name := "ego.exe"
	if chrome {
		name = "chrome.exe"
	}
	cmd := exec.Command(systemTool("tasklist.exe"), "/FI", "IMAGENAME eq "+name, "/FO", "CSV", "/NH")
	setup(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return false, errors.New("브라우저 실행 상태를 확인할 수 없습니다.")
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "\""+name+"\",") {
			return true, nil
		}
	}
	if strings.Contains(string(out), "\"") {
		return false, errors.New("실행 목록을 확인할 수 없습니다.")
	}
	return false, nil
}
func verifyCLI(executable string) error {
	// Validate the local app publisher, without accepting a replacement executable on PATH.
	script := "$ErrorActionPreference='Stop'; $a=Get-AuthenticodeSignature -LiteralPath $env:CTE_SIGN_FILE; if ($a.Status -ne 'Valid' -or $a.SignerCertificate.Subject -notmatch '(?:^|,\\s*)O=CITRO LABS PTE\\. LIMITED(?:,|$)'){exit 1}"
	cmd := exec.Command(systemTool("WindowsPowerShell/v1.0/powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "CTE_SIGN_FILE="+executable)
	setup(cmd)
	if cmd.Run() != nil {
		return errors.New("ego-browser의 게시자 서명을 확인할 수 없습니다.")
	}
	return nil
}

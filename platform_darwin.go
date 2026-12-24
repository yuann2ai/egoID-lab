//go:build darwin

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func setup(c *exec.Cmd) {}
func message(title, text string, question bool) bool {
	script := "on run argv\nset t to item 1 of argv\nset msg to item 2 of argv\n"
	if question {
		script += "set answer to display dialog msg with title t buttons {\"건너뛰기\",\"가져오기\"} default button 1 cancel button 1\nreturn button returned of answer"
	} else {
		script += "display dialog msg with title t buttons {\"확인\"} default button 1"
	}
	b, err := exec.Command("/usr/bin/osascript", "-e", script+"\nend run", "--", title, text).Output()
	return err == nil && strings.TrimSpace(string(b)) == "가져오기"
}
func discoverHome() loc {
	home, _ := os.UserHomeDir()
	base := filepath.Join(home, "Library", "Application Support")
	return loc{filepath.Join(base, "Google", "Chrome"), filepath.Join(base, "Citro Labs", "ego lite"), filepath.Join(base, "ChromeToEgo"), filepath.Join(home, ".local", "bin", "ego-browser")}
}
func running(chrome bool) (bool, error) {
	name := "ego lite"
	if chrome {
		name = "Google Chrome"
	}
	cmd := exec.Command("/usr/bin/pgrep", "-x", name)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 1 {
		return false, nil
	}
	return false, errors.New("브라우저 실행 상태를 확인할 수 없습니다.")
}
func verifyCLI(executable string) error {
	path, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return errors.New("ego-browser 경로를 찾을 수 없습니다.")
	}
	data, err := exec.Command("/usr/bin/codesign", "-dv", "--verbose=4", path).CombinedOutput()
	if err != nil || !strings.Contains(strings.ToUpper(string(data)), "DEVELOPER ID APPLICATION: CITRO LABS PTE. LIMITED") || exec.Command("/usr/bin/codesign", "--verify", path).Run() != nil {
		return errors.New("ego-browser의 게시자 서명을 확인할 수 없습니다.")
	}
	return nil
}

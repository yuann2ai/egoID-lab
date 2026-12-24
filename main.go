package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const appTitle = "Chrome → ego  |  새 프로필 가져오기"
const version = "1.0.0"

func attempts(dir string) (map[string]bool, error) {
	m := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "record-") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		var item identity
		if err != nil || json.Unmarshal(raw, &item) != nil || len(item.Account) != 64 || len(item.ID) != 64 || len(item.Folder) != 64 || entry.Name() != "record-"+item.Account+".json" {
			return nil, errors.New("이전 가져오기 결과를 먼저 확인하세요.")
		}
		m[item.Account] = true
		m[item.ID] = true
		m[item.Folder] = true
	}
	return m, nil
}
func inventory(l loc, b baseline) (catalog, catalog, report, error) {
	c, err := readCatalog(l.chrome)
	if err != nil {
		return nil, nil, report{}, fmt.Errorf("Chrome 목록을 확인할 수 없습니다. %w", err)
	}
	e, err := readCatalog(l.ego)
	if err != nil {
		return nil, nil, report{}, fmt.Errorf("ego 목록을 확인할 수 없습니다. %w", err)
	}
	tried, err := attempts(l.dir)
	if err != nil {
		return nil, nil, report{}, err
	}
	return c, e, evaluate(c, e, b, tried), nil
}
func checkPrereqs(l loc) error {
	if err := verifyCLI(l.cli); err != nil {
		return err
	}
	return checkTool(localCLI(l.cli))
}
func settingsAfter(l loc, id string, a candidate, before catalog, browser browser, initial view) error {
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		current, err := readCatalog(l.ego)
		if err == nil {
			got, ok := newDestination(before, current, a)
			if ok && got == id && current[id].Name == a.Label {
				v, err := live(browser)
				if err != nil || !v.contains(initial) || !v.has(id) || len(v.Profiles) != len(initial.Profiles)+1 {
					return errors.New("가져온 뒤 기존 프로필과 스페이스를 모두 확인할 수 없습니다.")
				}
				return nil
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	return errors.New("이름 저장 여부를 확인하지 못했습니다. 같은 계정을 다시 가져오지 마세요.")
}
func ensureReady() error {
	if on, err := running(true); err != nil || on {
		return errors.New("Chrome이 실행 중입니다. 가져오기가 Chrome 종료를 요청할 수 있어 여기서 멈췄습니다. Chrome 작업을 저장하고 직접 종료한 후 다시 실행하세요.")
	}
	if on, err := running(false); err != nil || !on {
		return errors.New("ego lite를 먼저 열고 첫 설정을 완료해 주세요.")
	}
	return nil
}
func transfer(l loc, b baseline, choice candidate, client browser) error {
	if err := ensureReady(); err != nil {
		return err
	}
	if err := checkPrereqs(l); err != nil {
		return err
	}
	before, err := live(client)
	if err != nil {
		return err
	}
	sources, err := sourceList(client)
	if err != nil {
		return err
	}
	c, e, plan, err := inventory(l, b)
	if err != nil {
		return err
	}
	found := false
	for _, p := range plan.New {
		if p == choice {
			found = true
		}
	}
	if !found || !strings.EqualFold(sources[choice.Dir], choice.Mail) || !checkedSource(l.chrome, choice) {
		return errors.New("목록과 Chrome 계정이 일치하지 않아 가져오기를 중단했습니다.")
	}
	for _, p := range before.Profiles {
		if _, known := e[p.ID]; !known {
			return errors.New("저장된 목록과 실행 중인 프로필이 다릅니다.")
		}
	}
	if err := ensureReady(); err != nil {
		return err
	}
	key := b.key(choice.Dir, c[choice.Dir])
	// Reserve before calling the importer. An interrupted run must never result in a second import.
	if exclusive(filepath.Join(l.dir, "record-"+key.Account+".json"), key) != nil {
		return errors.New("이 계정에 대해 이미 요청이 있거나 기록을 저장할 수 없습니다.")
	}
	if err := importOne(client, choice); err != nil {
		return err
	}
	id, err := awaitDestination(l.ego, e, choice)
	if err != nil {
		return err
	}
	if err := rename(client, id, choice, before); err != nil {
		return err
	}
	return settingsAfter(l, id, choice, e, client, before)
}
func describe(l loc) (string, error) {
	b, err := load(l.dir)
	if err != nil {
		return "", err
	}
	_, _, r, err := inventory(l, b)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("version=%s baseline=%d chrome=%d ego=%d existing=%d added=%d eligible=%d hold=%d review=%d", version, r.Baseline, r.Chrome, r.Ego, r.Known, r.Linked, len(r.New), r.Held, r.Review), nil
}
func execute(l loc, args []string) (string, error) {
	if len(args) > 1 {
		return "", errors.New("bad arguments")
	}
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			return version, nil
		case "--init":
			c, err := readCatalog(l.chrome)
			if err != nil {
				return "", err
			}
			if os.MkdirAll(l.dir, 0700) != nil {
				return "", errors.New("기준 목록 폴더 생성 실패")
			}
			s, err := os.Lstat(l.dir)
			if err != nil || !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("기준 목록 경로 확인 실패")
			}
			err = initialize(c, l.dir)
			if err != nil && !os.IsExist(err) {
				return "", errors.New("기준 목록 저장 실패")
			}
			b, err := load(l.dir)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("baseline=%d chrome=%d", len(b.Existing), len(c)), nil
		case "--check":
			return describe(l)
		case "--verify":
			out, err := describe(l)
			if err != nil {
				return "", err
			}
			if err = checkPrereqs(l); err != nil {
				return "", err
			}
			on, err := running(false)
			if err != nil {
				return "", err
			}
			chrome, err := running(true)
			if err != nil {
				return "", err
			}
			out += fmt.Sprintf(" signed=yes cli=yes chromeRunning=%t egoRunning=%t", chrome, on)
			if on {
				v, err := live(localCLI(l.cli))
				if err != nil {
					return "", err
				}
				src, err := sourceList(localCLI(l.cli))
				if err != nil {
					return "", err
				}
				out += fmt.Sprintf(" visible=%d spaces=%d importable=%d", len(v.Profiles), len(v.Spaces), len(src))
			}
			return out, nil
		default:
			return "", errors.New("지원하는 명령은 --init, --check, --verify, --version입니다.")
		}
	}
	b, err := load(l.dir)
	if err != nil {
		return "", err
	}
	_, _, r, err := inventory(l, b)
	if err != nil {
		return "", err
	}
	if len(r.New) == 0 {
		return r.String() + "\n\n변경한 데이터가 없습니다.", nil
	}
	if err := ensureReady(); err != nil {
		return "", fmt.Errorf("%s\n\n%w", r.String(), err)
	}
	for _, p := range r.New {
		prompt := fmt.Sprintf("%s\n\n%s  →  %s\n\n이 프로필만 이 PC의 ego로 가져올까요?\nChrome의 북마크, 방문 기록, 쿠키, 로그인 데이터 등이 복사될 수 있습니다. 기존 프로필과 기본 브라우저는 유지합니다.\n\n건너뛴 항목은 다음 실행 때 다시 표시합니다.", r.String(), p.Mail, p.Label)
		if !message(appTitle, prompt, true) {
			continue
		}
		if err = transfer(l, b, p, localCLI(l.cli)); err != nil {
			return "", err
		}
		return p.Label + " 프로필을 추가했습니다. 기존 프로필과 스페이스 목록을 확인했습니다.\n나머지 항목은 다음 실행에서 확인할 수 있습니다.", nil
	}
	return "선택한 프로필이 없어 변경하지 않았습니다.", nil
}
func main() {
	msg, err := execute(discoverHome(), os.Args[1:])
	if err != nil {
		msg = err.Error()
	}
	if len(os.Args) == 1 {
		message(appTitle, msg, false)
	} else {
		fmt.Println(msg)
	}
	if err != nil {
		os.Exit(1)
	}
}
